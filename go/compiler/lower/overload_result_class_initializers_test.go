package lower

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/load"
)

const overloadClassInitializerShape = `interface Node { readonly kind: number }
interface Tagged extends Node { readonly kind: 1 }
function tag(n: Node, sure: true): Tagged;
function tag(n: Node, sure: boolean): Node;
function tag(n: Node, sure: boolean): Node { return n; }
const n: Node = {kind: KIND};
CLASS
const c = new C();
console.log('after');
`

// Mutant run and restored: bypass both noteOverloadCall and overloadResultCheck for the field call.
// Without the initializer walk the lying program prints after; with it, lowering panics naming
// the call lowered without its result check, before either backend can build the program.
func TestOverloadClassInitializers(test *testing.T) {
	test.Parallel()
	for _, row := range []struct{ name, declaration string }{
		{"instance", "class C { value = tag(n, true); }"},
		{"generic instance stays on notes", "class C<T> { value = tag(n, true); }"},
		{"static block", "class C { static { const value = tag(n, true); console.log(String(value.kind)); } }"},
		{"static field", "class C { static value = tag(n, true); }"},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			source := strings.Replace(overloadClassInitializerShape, "CLASS", row.declaration, 1)
			honest := lowersAndAgreesWithNodeAs(test, strings.Replace(source, "KIND", "1", 1), ".ts")
			if honest.OverloadResultChecks.Checked != 1 {
				test.Fatalf("want one checked call, got %+v", honest.OverloadResultChecks)
			}
			lie := strings.Replace(source, "KIND", "2", 1)
			overloadCheckStops(test, lie, "", "overload 1 of tag result at ", ": expected Tagged")
		})
	}
}

func TestOverloadUnconstructedClassInitializers(test *testing.T) {
	test.Parallel()
	for _, exported := range []bool{false, true} {
		name := "unused"
		prefix := ""
		if exported {
			name = "exported without importers"
			prefix = "export "
		}
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			source := strings.Replace(
				overloadClassInitializerShape,
				"CLASS",
				prefix+"class C { value = tag(n, true); }",
				1,
			)
			source = strings.Replace(source, "const c = new C();\n", "", 1)
			program := lowersAndAgreesWithNodeAs(test, strings.Replace(source, "KIND", "2", 1), ".ts")
			if counts := program.OverloadResultChecks; counts.Checked != 0 || counts.Proven != 0 || counts.Erased != 0 {
				test.Fatalf("unlowered field acquired a call: %+v", counts)
			}
		})
	}
}

// Static execution does not imply that the instance field was lowered.
func TestOverloadUnusedInstanceBesideStaticBlock(test *testing.T) {
	test.Parallel()
	source := strings.Replace(
		overloadClassInitializerShape,
		"CLASS",
		"class C { value = tag(n, true); static { console.log('static'); } }",
		1,
	)
	source = strings.Replace(source, "const c = new C();\n", "", 1)
	program := lowersAndAgreesWithNodeAs(test, strings.Replace(source, "KIND", "2", 1), ".ts")
	if program.OverloadResultChecks.Checked != 0 {
		test.Fatalf("unused instance call was lowered: %+v", program.OverloadResultChecks)
	}
}

// The audit must find a missing call independently of the notes. Removing its
// initializer walk makes this valid AST with an unsettled narrow call pass.
func TestOverloadClassInitializerAuditCatchesMissingCall(test *testing.T) {
	test.Parallel()
	source := strings.ReplaceAll(overloadClassInitializerShape, "KIND", "2")
	source = strings.Replace(source, "CLASS", "class C { value = tag(n, true); }", 1)
	program, loadError := load.Load([]string{writeAgreementSource(test, "main.ts", source)})
	if loadError != nil {
		test.Fatal(loadError)
	}
	checked, release := program.Checker(context.Background(), program.Files()[0])
	defer release()
	var class *ast.Node
	var root *ast.Node
	var find ast.Visitor
	find = func(node *ast.Node) bool {
		if node.Kind == ast.KindClassDeclaration {
			class = node
			root = node.Members()[0].AsPropertyDeclaration().Initializer
			return true
		}
		return node.ForEachChild(find)
	}
	program.Files()[0].AsNode().ForEachChild(find)
	if root == nil {
		test.Fatal("missing initializer")
	}
	overload := checked.GetResolvedSignature(root).Declaration()
	lowering := lowering{
		program:           program,
		checker:           checked,
		narrowOverloads:   map[*ast.Node]bool{overload: true},
		classInitializers: map[*ast.Node]map[*ast.Node]bool{class: {root: true}},
	}
	want := fmt.Sprintf(
		"lower: compiler bug: a call to an overload accepted narrow at %s lowered without its result check",
		program.Where(root),
	)
	defer func() {
		if got := recover(); got != want {
			test.Fatalf("want %q, got %v", want, got)
		}
	}()
	lowering.checkOverloadResults(nil)
}
