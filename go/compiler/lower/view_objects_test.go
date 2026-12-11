package lower

import (
	"github.com/system-inc/adamic/go/compiler/ir"
	"strings"
	"testing"
)

// Ruling: Adamic.md#casts.shape-conformance-eraser.
func TestViewObjectContractsAreAvailableToEraser(test *testing.T) {
	test.Parallel()
	// .ts, where the cast stays a checked view: in .a a downcast whose checks no proof erases is refused (#m8dvvmf).
	program, lowerSourceAsError := lowerSourceAs(test, `interface Base {readonly kind:'box'|'other'}
 interface Box extends Base {readonly kind:'box';readonly child:{readonly ready:boolean}}
 function visit(node:Base):boolean {return (node as Box).child.ready}
 const raw={kind:'box' as const,child:{ready:true}}; console.log(String(visit(raw)));`, ".ts")
	if lowerSourceAsError != nil {
		test.Fatal(lowerSourceAsError)
	}
	found := false
	for _, function := range program.Functions {
		walk(function.Body, func(node any) bool {
			if property, ok := node.(ir.Property); ok && property.Name == "child" && property.View != "" {
				if property.ViewContract == 0 {
					test.Fatal("object read has no semantic contract for the eraser")
				}
				contract := program.ViewContracts[int(property.ViewContract)-1]
				if contract.Kind != ir.ViewObject || len(contract.Fields) != 1 || contract.Fields[0].Name != "ready" {
					test.Fatalf("incomplete child contract: %#v", contract)
				}
				field := program.ViewContracts[int(contract.Fields[0].Contract)-1]
				if field.Kind != ir.ViewScalar || field.Of != ir.Boolean {
					test.Fatalf("missing scalar child contract: %#v", field)
				}
				found = true
			}
			return true
		})
	}
	if !found {
		test.Fatal("no transitive object read found")
	}
}

// Rule C's source-slot certificate (#2msw6t8): a plain write of view.child lowers, and raw's reads of the
// slot, at a type that doesn't hold the { ready } the view wrote, are checked under their receiver's key,
// so raw.child.other stops loudly where it would have read past the new object (go/tests/oracle's
// TestSourceSlotCertificate runs it). A destructuring write keeps the stop. .ts, since .a refuses the
// downcast first (#m8dvvmf).
// Ruling: Adamic.md#shapes.optional-widening-end-state.
// Ruling: Adamic.md#shapes.view-field-write.
func TestViewObjectWritesNeedSourceCertificate(test *testing.T) {
	test.Parallel()
	source := func(assignment string) string {
		return `interface Base {readonly kind:'box'|'other'}
  interface Box extends Base {readonly kind:'box';child:{ready:boolean}}
  const raw={kind:'box' as const,child:{ready:true,other:42}};
  const held:Base=raw;const view=held as Box;` + assignment + `console.log(String(raw.child.other));`
	}
	program, lowerSourceAsError := lowerSourceAs(test, source(`view.child={ready:true};`), ".ts")
	if lowerSourceAsError != nil {
		test.Fatal(lowerSourceAsError)
	}
	reads := map[string]bool{}
	inspect := func(node any) bool {
		if read, ok := node.(ir.Property); ok && (read.Name == "child" || read.Name == "other") {
			reads[read.Name] = true
			if !program.CheckedRead(read) {
				test.Errorf("raw's read of %s, which may hold the view's narrower write, is unchecked", read.Name)
			}
		}
		return true
	}
	walk(program.Main, inspect)
	for _, function := range program.Functions {
		walk(function.Body, inspect)
	}
	if !reads["child"] || !reads["other"] {
		test.Fatalf("raw.child.other's reads not found: %v", reads)
	}
	_, lowerSourceAsError = lowerSourceAs(test, source(`({child:view.child}={child:{ready:true}});`), ".ts")
	// Since #5qx6qv4 the certificate's stop is held for the write's statement, and the invariance rule answers
	// the destructuring literal first (4:54); the write still never lowers.
	if lowerSourceAsError == nil || !strings.Contains(lowerSourceAsError.Error(), "adamic/invariant-mutable") {
		test.Fatalf("a destructuring write through the view: want it stopped, got %v", lowerSourceAsError)
	}
}

// The declared part of W (#2msw6t8): the view writes a value raw's type holds, so the writes alone would
// leave raw.child unchecked, but Box declares child narrower than raw reads it, so the read is checked
// under its receiver's key, as certifySourceSlots writes it. No road reaches an absent slot at a type
// narrower than a declaration's, so this program agrees with Node either way (go/tests/oracle's
// declared_narrower.ts), and this key is the only witness. Mutant: the declared part dropped
// (sourceSlotDeclared not called), and the read goes unchecked.
// Ruling: Adamic.md#shapes.view-field-write.
func TestViewObjectWriteHeldToDeclaredTypes(test *testing.T) {
	test.Parallel()
	program, lowerSourceAsError := lowerSourceAs(test, `interface Base { readonly kind: "box" | "other" }
interface Box extends Base { readonly kind: "box"; child: { ready: boolean } }
const raw = { kind: "box" as const, child: { ready: true, other: 42 } };
const held: Base = raw;
const view = held as Box;
const fuller = { ready: false, other: 7 };
view.child = fuller;
console.log(String(raw.child.other));
`, ".ts")
	if lowerSourceAsError != nil {
		test.Fatal(lowerSourceAsError)
	}
	reads := 0
	inspect := func(node any) bool {
		if read, ok := node.(ir.Property); ok && read.Name == "child" {
			reads++
			if key := ir.CheckedFieldKey(read.ViewReceiverTypeId, read.Name); !program.CheckedFields[key] {
				test.Errorf(
					"raw.child, read at a type Box's declaration of child doesn't fit, isn't checked: no %q in CheckedFields",
					key,
				)
			}
		}
		return true
	}
	walk(program.Main, inspect)
	for _, function := range program.Functions {
		walk(function.Body, inspect)
	}
	if reads != 1 {
		test.Fatalf("%d reads of child, want raw.child's one", reads)
	}
}
