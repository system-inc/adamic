package lower

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/compiler/load"
)

func TestNeverFrameMarkerRoads(test *testing.T) {
	test.Parallel()
	for _, pin := range []struct {
		name      string
		holds     bool
		nodeTypes bool
	}{
		{"f_debug", true, false}, {"f_nullish", true, false}, {"f_cycle", true, false},
		{"f_function", true, false}, {"f_cycle_only", false, false}, {"callback", false, false},
		{"f_alias", false, false}, {"f_namespace_alias", false, false},
		{"f_destructured", false, false}, {"f_call", false, false}, {"f_apply", false, false},
		{"f_typeof", false, false}, {"f_name", false, false}, {"f_length", false, false},
		{"f_compare", false, false}, {"f_stored", false, false}, {"f_default", false, false},
		{"f_called_marker", false, false},
		{"f_arguments", false, false}, {"c01", false, false},
		// These roads resolve to the library member. The write refusals
		// are what keep these programs from replacing the stack hooks.
		{"c02", true, true}, {"c02_node", true, false},
		{"c03", true, true}, {"c03_node", true, false},
	} {
		test.Run(pin.name, func(test *testing.T) {
			test.Parallel()
			inputs := []string{
				filepath.Join("..", "..", "internal", "oracle", "testdata", "never_parameter", pin.name+".ts"),
			}
			if pin.nodeTypes {
				// Supply the library for the proof without changing the original bytes.
				inputs = append(inputs, writeAgreementSource(test, "node-types.ts", "import 'node:process';\n"))
			}
			program, loadError := load.Load(inputs)
			if loadError != nil {
				test.Fatal(loadError)
			}
			entry := program.Files()[0]
			checked, release := program.Checker(context.Background(), entry)
			defer release()
			lowering := &lowering{program: program, checker: checked}
			name := "assertNever"
			if pin.name == "callback" {
				name = "never1"
			}
			for _, declaration := range entry.Statements.Nodes {
				if declaration.Kind == ast.KindFunctionDeclaration && declaration.Name().Text() == name {
					if got := lowering.directOnlyNeverFunction(declaration); got != pin.holds {
						test.Fatalf("directOnlyNeverFunction = %t, want %t", got, pin.holds)
					}
					return
				}
			}
			test.Fatalf("%s declaration missing", name)
		})
	}
}
