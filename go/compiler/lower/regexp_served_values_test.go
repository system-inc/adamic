package lower

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// The receiver exemption reads the declared type, never a generic instantiation, a union's
// common member or an intersection's library arm. The source need not lower to test those types.
func TestRegExpServedReceiverExemption(test *testing.T) {
	test.Parallel()
	const source = `function probe<T extends RegExp>(typed: RegExp, union: RegExp | { test?: (text: string) => boolean }, intersection: RegExp & { readonly label: string }, parameter: T, unknown: unknown, any: any): void {}`
	path := filepath.Join(test.TempDir(), "main.ts")
	if writeError := os.WriteFile(path, []byte(source), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	program, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	types, release := program.Checker(test.Context(), program.Files()[0])
	defer release()
	found := map[string]*checker.Type{}
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindParameter {
			found[node.Name().Text()] = types.GetTypeAtLocation(node.Name())
		}
		return node.ForEachChild(visit)
	}
	program.Files()[0].AsNode().ForEachChild(visit)
	for _, name := range []string{"typed", "union", "intersection", "parameter", "unknown", "any"} {
		if found[name] == nil {
			test.Fatalf("missing receiver %s", name)
		}
		if got, want := regexpServedReceiverIsRegExp(found[name]), name == "typed"; got != want {
			test.Errorf("%s exempt = %t, want %t", name, got, want)
		}
	}
}

func TestRegExpServedPresenceKeepsHostFrontiers(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name    string
		value   ir.Expression
		unknown bool
		sites   int
	}{
		{"regexp", ir.RegExpNew{}, false, 0},
		{"object", ir.ObjectLiteral{GraphTypes: []int{-1}}, false, 1},
		{"host", ir.NodeFsFile{Operation: "stat", Of: ir.Object}, true, 0},
		{"mixed_host", ir.Conditional{
			WhenTrue: ir.RegExpNew{},
			WhenNot:  ir.NodeFsFile{Operation: "stat", Of: ir.Object},
			Of:       ir.Object,
		}, true, 0},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			graph := newAllocationFlowGraph(&ir.Program{})
			graph.entry = regexpPresenceEntry
			reach := graph.ReachingAllocations(row.value)
			remaining := withoutRegExpPresenceSite(reach.Sites)
			if reach.Unknown != row.unknown || len(remaining) != row.sites {
				test.Fatalf("reach: %+v; remaining %v", reach, remaining)
			}
			if row.name == "regexp" && len(reach.Sites) != 1 {
				test.Fatal("proof edited its memoized sites")
			}
		})
	}
}
