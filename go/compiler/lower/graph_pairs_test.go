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
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// unplannedPair has no live road (go/tests/oracle/map_entries_pairs_test.go: every pair held as
// another type tried has its own type selected), so its words are pinned here directly, on
// graphAdoptionBoundary with synthetic sites (#dps0kp6, Runtime's condition): a pair whose type isn't a
// graph type but is assignable to one stops, a pair the checker didn't name stops, and a planned pair,
// or a program with nothing selected, doesn't.
//
// Mutant: unplannedPair returns nil, and "held as another type" and "unnamed" go red.
func TestGraphPairBoundary(test *testing.T) {
	test.Parallel()
	source := `interface Node { name: string; next: Node[] }
const node: Node = { name: 'a' + '', next: [] };
const pair: [string, Node] = ['a', node];
const held: readonly [string, Node] = pair;
console.log(held[0]);
`
	path := filepath.Join(test.TempDir(), "main.a")
	if writeError := os.WriteFile(path, []byte(source), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	program, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	checked, release := program.Checker(context.Background(), program.Files()[0])
	test.Cleanup(release)
	declared := map[string]*ast.Node{}
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindVariableDeclaration && ast.IsIdentifier(node.Name()) {
			declared[node.Name().Text()] = node.Name()
		}
		return node.ForEachChild(visit)
	}
	program.Files()[0].AsNode().ForEachChild(visit)
	pairType, heldType := checked.GetTypeAtLocation(declared["pair"]), checked.GetTypeAtLocation(declared["held"])
	if pairType == heldType {
		test.Fatal("the readonly tuple is the pair's own type: the test needs two")
	}
	boundary := func(selected []*checker.Type, planned bool, sites ...graphPairSite) error {
		lowering := &lowering{
			program:    program,
			checker:    checked,
			result:     &ir.Program{GraphTypes: map[int]bool{}},
			graphPairs: sites,
		}
		for _, each := range selected {
			lowering.result.GraphTypes[int(each.Id())] = true
		}
		if planned {
			lowering.result.GraphTypes[lowering.cycleTypeId(pairType)] = true
		}
		return (&cycleFinder{lowering: lowering, selected: selected}).graphAdoptionBoundary()
	}
	stops := func(name string, boundaryError error, want string) {
		var notYet *NotYet
		if !errors.As(boundaryError, &notYet) || !strings.Contains(notYet.What, want) {
			test.Errorf("%s: got %v, want NotYet naming %q", name, boundaryError, want)
		}
	}
	site := graphPairSite{node: declared["pair"], pair: pairType}
	stops(
		"held as another type",
		boundary([]*checker.Type{heldType}, false, site),
		"pair held as another graph type in a graph program",
	)
	stops(
		"unnamed",
		boundary([]*checker.Type{heldType}, false, graphPairSite{node: declared["pair"]}),
		"pair in a graph program, whose type the checker didn't name",
	)
	if boundaryError := boundary([]*checker.Type{heldType}, true, site); boundaryError != nil {
		test.Errorf("planned: got %v, want nil", boundaryError)
	}
	if boundaryError := boundary(nil, false, site); boundaryError != nil {
		test.Errorf("nothing selected: got %v, want nil", boundaryError)
	}
}
