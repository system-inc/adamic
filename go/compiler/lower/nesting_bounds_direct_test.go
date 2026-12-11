package lower

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/load"
)

// nestingBoundsProgram loads one .ts source and returns a bare lowering over it, its modules in
// moduleOrder, and the type of each named function parameter.
func nestingBoundsProgram(test *testing.T, source string) (*lowering, []*ast.SourceFile, map[string]*checker.Type) {
	test.Helper()
	path := filepath.Join(test.TempDir(), "main.ts")
	if writeError := os.WriteFile(path, []byte(source), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	program, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	file := program.Files()[0]
	checked, release := program.Checker(context.Background(), file)
	test.Cleanup(release)
	lowering := &lowering{program: program, checker: checked, entry: file}
	modules, moduleOrderError := lowering.moduleOrder(file)
	if moduleOrderError != nil {
		test.Fatal(moduleOrderError)
	}
	parameters := map[string]*checker.Type{}
	for _, statement := range file.Statements.Nodes {
		if statement.Kind != ast.KindFunctionDeclaration {
			continue
		}
		for _, parameter := range statement.AsFunctionDeclaration().Parameters.Nodes {
			parameters[parameter.Name().Text()] = checked.GetTypeAtLocation(parameter.Name())
		}
	}
	return lowering, modules, parameters
}

// The expansive-generic pre-pass (#ykd89v9) refuses a generic that instantiates itself deeper before any
// walk meets it, so no program reaches the bounds collectViewedElements (#k031ey0) and the cycle finder's
// use walk keep. Those bounds stay as defense, and a defense nothing tests is the code the next edit
// deletes without noticing (Compiler, on #ykd89v9). These tests call each walk directly, past the
// pre-pass, as TestRecordStorageNestingBoundsTheWalk calls sameRecordStorage, so each bound keeps a red
// witness. Mutants (nesting-bounds-direct.mutants.md): each walk's enter forced ok, and its test runs
// until Go's timeout.

// collectViewedElements, called on its own over a predicate view whose target reaches a growing generic,
// stops at that view in its own words.
func TestCollectViewedElementsBoundsAGrowingGenericDirectly(test *testing.T) {
	test.Parallel()
	lowering, modules, _ := nestingBoundsProgram(
		test,
		`interface Grow<T> { readonly value?: T; readonly next?: Grow<Grow<T>> }
interface N { readonly kind: number; readonly grow?: Grow<number> }
interface Id extends N { readonly kind: 1; readonly text: string }
function isId(n: N): n is Id { return n.kind === 1; }
const id: Id = { kind: 1, text: "a" };
const n: N = id;
if (isId(n)) { console.log(n.text); }
`,
	)
	collectViewedElementsError := lowering.collectViewedElements(modules)
	var notYet *NotYet
	if !errors.As(collectViewedElementsError, &notYet) ||
		!strings.Contains(notYet.What, "instantiates itself deeper at each step") {
		test.Fatalf("got %v, want the view pre-pass's own stop at its bound", collectViewedElementsError)
	}
}

// The cycle finder's use walk, handed Own<number> on its own, notes the first type past its bound and
// stops, having noted a handful of types rather than one for every level.
func TestCycleFinderUseBoundsAGrowingGenericDirectly(test *testing.T) {
	test.Parallel()
	lowering, _, parameters := nestingBoundsProgram(
		test,
		`interface Own<T> { readonly next: Own<Own<T>> | undefined; readonly v: T; }
function hold(own: Own<number>): void {}
`,
	)
	finder := &cycleFinder{lowering: lowering, where: map[*checker.Type]*ast.Node{}}
	finder.use(parameters["own"], nil)
	if finder.deepest == nil {
		test.Fatal("the use walk ended without meeting its bound, so it isn't the bound that ended it")
	}
	if len(finder.where) > 64 {
		test.Errorf("%d types noted, want at most 64", len(finder.where))
	}
}
