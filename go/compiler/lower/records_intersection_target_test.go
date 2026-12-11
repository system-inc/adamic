package lower

import (
	"context"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// sameRecordStorage's verdict on an intersection on either side (#mft3zc6). One of plain shapes is held
// as a fixed object, so it's judged as one: a record seen as it, a finite Partial<Record<K, V>> or an
// index signature, isn't the same storage, nor is it seen as one of those, nor is a fixed object whose
// field is a record where the intersection's is fixed, while a fixed object with the same fields is, seen
// either way. An intersection with a dictionary member isn't one objectIntersection holds, and keeps the
// answer present's nil gives.
func TestSameRecordStorageFixedIntersection(test *testing.T) {
	test.Parallel()
	const prelude = "type Entry = { count?: number } & { count?: number };\n" +
		"type Nested = { inner: { count?: number } } & { label?: string };\n" +
		"type Mixed = Record<string, number> & { readonly id: number };\n"
	for _, probe := range []struct {
		name, from, to string
		same           bool
	}{
		{"partial_record", `Partial<Record<"count", number>>`, "Entry", false},
		{"index_signature", "{ [key: string]: number }", "Entry", false},
		{"fixed_object", "{ count?: number; label: string }", "Entry", true},
		{"nested_record_field", "{ inner: Record<string, number> }", "Nested", false},
		{"nested_fixed_field", "{ inner: { count?: number; extra: string } }", "Nested", true},
		{"dictionary_member", "Record<string, number>", "Mixed", true},
		{"source_partial_record", "Entry", `Partial<Record<"count", number>>`, false},
		{"source_index_signature", "Entry", "{ [key: string]: number | undefined }", false},
		{"source_fixed_object", "Entry", "{ count?: number }", true},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			lowering, from, to := sameRecordStorageParameters(
				test,
				prelude+"function view(from: "+probe.from+", to: "+probe.to+"): void {}\n",
			)
			if got := lowering.sameRecordStorage(from, to, newRecordStorageWalk()); got != probe.same {
				test.Errorf("sameRecordStorage(%s, %s) = %t, want %t", probe.from, probe.to, got, probe.same)
			}
		})
	}
}

// sameRecordStorageParameters loads source as a .ts program and gives back a lowering over its checker
// and the types of its last function's parameters from and to.
func sameRecordStorageParameters(test *testing.T, source string) (*lowering, *checker.Type, *checker.Type) {
	test.Helper()
	program, loadError := load.Load([]string{writeAgreementSource(test, "main.ts", source)})
	if loadError != nil {
		test.Fatal(loadError)
	}
	file := program.Files()[0]
	checked, release := program.Checker(context.Background(), file)
	test.Cleanup(release)
	statement := file.Statements.Nodes[len(file.Statements.Nodes)-1]
	if statement.Kind != ast.KindFunctionDeclaration {
		test.Fatalf("last statement is %v, want the function view", statement.Kind)
	}
	parameters := statement.AsFunctionDeclaration().Parameters.Nodes
	return &lowering{
		checker: checked,
		program: program,
		result:  &ir.Program{},
	}, checked.GetTypeAtLocation(parameters[0].Name()), checked.GetTypeAtLocation(parameters[1].Name())
}
