package lower

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

func TestClockGenericReturnsT01Shapes(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct {
		name, shape string
		supported   bool
	}{
		{
			"nested readonly fields",
			`{ readonly left: { readonly text: string; readonly generated: boolean }; readonly children: readonly string[] }`,
			true,
		},
		{"callable", `{ (): string; readonly left: { readonly text: string } }`, false},
		{"constructable", `{ new (): { text: string }; readonly left: { readonly text: string } }`, false},
		{"indexed", `{ readonly [key: string]: unknown; readonly left: { readonly text: string } }`, false},
		{"container intersection", `readonly string[]`, false},
		{"nested callable", `{ readonly field: () => string }`, false},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			source := `interface Base<T> { readonly token: T; } function make(): (Base<"="> & ` +
				probe.shape +
				`) | undefined { return undefined; } console.log(typeof make());`
			_, lowerSourceError := lowerSource(test, source)
			if probe.supported {
				if lowerSourceError != nil {
					test.Fatal(lowerSourceError)
				}
				return
			}
			var stop *NotYet
			var refusal *Refused
			if !errors.As(lowerSourceError, &stop) && !errors.As(lowerSourceError, &refusal) {
				test.Fatalf("want unsupported shape stop, got %v", lowerSourceError)
			}
		})
	}
	test.Run("null remains distinct", func(test *testing.T) {
		test.Parallel()
		_, lowerSourceError := lowerSource(test, `interface Base<T> { readonly token: T; }
function make(): (Base<"="> & { readonly left: { readonly text: string } }) | undefined | null { return null; }
console.log(typeof make());`)
		// The intersection is an object, so the union is the boxed one that keeps null apart from
		// undefined (object_intersection_fields/null_distinct.a holds that to Node on both backends).
		if lowerSourceError != nil {
			test.Fatal(lowerSourceError)
		}
	})

}

// A branded primitive is an intersection whose parts aren't all type references. Asking the
// string part for type arguments made the checker dereference nil (x1 of views slice 1,
// notyet_element_access/paths.a). The intersection view proof still declines it;
// independent phantom-primitive representation now lowers it as its scalar base.
func TestClockGenericReturnsT01SupportsPhantomPrimitives(test *testing.T) {
	test.Parallel()
	for _, source := range []string{
		`type Path = string & { __pathBrand: void }; function read(values: readonly Path[], index: number): Path | undefined { return values[index]; } console.log(typeof read([], 0));`,
		`type Count = number & { __countBrand: void }; function read(values: readonly Count[], index: number): Count | undefined { return values[index]; } console.log(typeof read([], 0));`,
	} {
		_, lowerSourceError := lowerSource(test, source)
		if lowerSourceError != nil {
			test.Fatalf("phantom primitive result did not lower: %v", lowerSourceError)
		}
	}
}

// Reject null at the signature proof itself. A later body or call refusal must
// not hide a mutant which merges null with the missing object representation.
func TestClockGenericReturnsT01RejectsNullBeforeBody(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "probe.a")
	source := `interface Base<T> { readonly token: T; }
function make(): (Base<"="> & { readonly left: { readonly text: string } }) | undefined | null { return null; }
console.log(typeof make());`
	if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	program, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	file := program.Files()[0]
	checked, release := program.Checker(context.Background(), file)
	defer release()
	lowering := &lowering{program: program, checker: checked}
	requireClockSignaturePositiveControl(test)
	found := false
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindFunctionDeclaration && node.Name() != nil && node.Name().Text() == "make" {
			found = true
			result := checked.GetReturnTypeOfSignature(checked.GetSignatureFromDeclaration(node))
			if held, known := lowering.clockGenericReturnsT01(result); known {
				test.Errorf("null and undefined admitted with one representation: %v", held)
			}
		}
		node.ForEachChild(visit)
		return false
	}
	file.AsNode().ForEachChild(visit)
	if !found {
		test.Fatal("missing checked make signature")
	}
}

// An index signature must be rejected by this proof even when the body returns
// undefined and later passes independently refuse the erased index shape.
func TestClockGenericReturnsT01RejectsIndexBeforeBody(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "probe.a")
	source := `interface Base<T> { readonly token: T; }
function make(): (Base<"="> & { readonly [key: string]: unknown; readonly left: { readonly text: string } }) | undefined { return undefined; }
console.log(typeof make());`
	if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	program, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	file := program.Files()[0]
	checked, release := program.Checker(context.Background(), file)
	defer release()
	lowering := &lowering{program: program, checker: checked}
	requireClockSignaturePositiveControl(test)
	found := false
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindFunctionDeclaration && node.Name() != nil && node.Name().Text() == "make" {
			found = true
			result := checked.GetReturnTypeOfSignature(checked.GetSignatureFromDeclaration(node))
			if held, known := lowering.clockGenericReturnsT01(result); known {
				test.Errorf("indexed object admitted by the finite-shape proof: %v", held)
			}
		}
		node.ForEachChild(visit)
		return false
	}
	file.AsNode().ForEachChild(visit)
	if !found {
		test.Fatal("missing checked make signature")
	}
}

// The rejecting proof must still admit its supported finite object signature.
func requireClockSignaturePositiveControl(test *testing.T) {
	test.Helper()
	graph, statements := namespaceGraphForTest(test, `interface Base<T> { readonly token: T; }
 function make(): (Base<"="> & { readonly left: { readonly text: string } }) | undefined { return undefined; }`)
	for _, node := range statements {
		if node.Kind == ast.KindFunctionDeclaration {
			checked := graph.lowering.checker
			result := checked.GetReturnTypeOfSignature(checked.GetSignatureFromDeclaration(node))
			if held, known := graph.lowering.clockGenericReturnsT01(result); !known || held != ir.Object {
				test.Fatalf("supported signature lost its object representation: held=%v known=%t", held, known)
			}
			return
		}
	}
	test.Fatal("missing supported make signature")
}
