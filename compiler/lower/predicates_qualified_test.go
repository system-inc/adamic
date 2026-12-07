package lower

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/compiler/ir"
	"github.com/system-inc/adamic/compiler/load"
)

func TestQualifiedPredicateCallsLower(test *testing.T) {
	test.Parallel()
	for _, shape := range []string{
		"namespace",
		"type",
		"each",
		"defined",
		"reexport",
		"module",
		"nested",
		"false_read",
	} {
		for _, suffix := range []string{"_truth", "_lie"} {
			test.Run(shape+suffix, func(test *testing.T) {
				test.Parallel()
				path := filepath.Join(
					"..", "..", "internal", "oracle", "testdata", "predicate_qualified", shape+suffix, "main.ts",
				)
				program, loadError := load.Load([]string{path})
				if loadError != nil {
					test.Fatal(loadError)
				}
				if _, lowerError := Lower(context.Background(), program); lowerError != nil {
					test.Fatal(lowerError)
				}
			})
		}
	}
}

func TestQualifiedPredicateValueAndWriteRefusals(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ path, reason string }{
		{"impostor.ts", "an indirect call of a checked predicate overload"},
		{"namespace_typed_impostor.ts", "an indirect call of a checked predicate overload"},
		{"mutable.ts", "an indirect call of a checked predicate"},
		{"mutable_alias.ts", "an indirect call of a checked predicate"},
		{"member_write.a", "replacing a namespace export; exported functions and constants have fixed identity"},
		{"namespace_import/main.a", "TS2540: Cannot assign to 'f' because it is a read-only property"},
		{"named_import/main.a", "TS2632: Cannot assign to 'f' because it is an import"},
	} {
		test.Run(probe.path, func(test *testing.T) {
			test.Parallel()
			program, loadError := load.Load([]string{filepath.Join("testdata/predicate_qualified_refused", probe.path)})
			refusalError := loadError
			if loadError == nil {
				_, refusalError = Lower(context.Background(), program)
			}
			if refusalError == nil || !strings.Contains(refusalError.Error(), probe.reason) {
				test.Fatalf("want %q, got %v", probe.reason, refusalError)
			}
		})
	}
}

// This is the false-side fixture with the walk live, not merely a qualified call
// whose predicate has a body proof. The identifier-only valueCall mutant stops
// its n.y read as NotYet, although the static call checks both directions.
func TestQualifiedPredicateFalseSideReadLowers(test *testing.T) {
	test.Parallel()
	path := filepath.Join(
		"..", "..", "internal", "oracle", "testdata", "predicate_qualified", "false_read_truth", "main.ts",
	)
	source, readError := os.ReadFile(path)
	if readError != nil {
		test.Fatal(readError)
	}
	if _, lowerTypeScriptAssertionSourceError := lowerTypeScriptAssertionSource(
		test,
		string(source),
	); lowerTypeScriptAssertionSourceError != nil {
		test.Fatal(lowerTypeScriptAssertionSourceError)
	}
}

// A qualified call alone must not turn on the value-escape switch through the
// carrier's type walk after escapingReference has correctly called it direct.
func TestQualifiedPredicateCallsAreNotValueEscapes(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "main.ts")
	source := `namespace ts { export function isNumber(v: number | string): v is number { return true; } } function use(v: number | string): void { if (ts.isNumber(v)) console.log("yes"); } use(7);`
	if writeError := os.WriteFile(path, []byte(source), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	program, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	checker, release := program.Checker(context.Background(), program.Files()[0])
	defer release()
	lowering := &lowering{program: program, checker: checker, result: &ir.Program{}}
	walk := predicateFalseFlow{lowering: lowering, checked: map[*ast.Node]bool{}}
	if walk.escapes() {
		test.Fatal("a direct qualified call was counted as an escaped predicate value")
	}
}
