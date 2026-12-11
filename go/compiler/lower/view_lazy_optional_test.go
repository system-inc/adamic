package lower

import (
	"errors"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// An optional checked read reaches emission only in a shape both emitters can give undefined for
// (#1yr7rdh): an absent field through the union adapter when its union holds undefined, and a ?.
// read through the adapter or in place, but neither for a callable. Every other optional read stops
// at the read, never at an emitter's compiler bug. Mutants: dropping either new refusal, or the
// in-place Absent one, which lowers the read for an emitter that panics on it.
func TestOptionalCheckedReadsReachOnlyWhatEmissionCanSay(test *testing.T) {
	test.Parallel()
	union := ir.ViewContract{Kind: ir.ViewUnion, Name: "Identifier | undefined", Of: ir.Object, Undefined: true}
	for _, testCase := range []struct {
		name     string
		contract ir.ViewContract
		read     ir.Property
		emitted  bool
	}{
		{"absent through a union holding undefined", union, ir.Property{Of: ir.Union, Absent: true}, true},
		{
			"?. through a union",
			ir.ViewContract{Kind: ir.ViewUnion, Name: "Identifier | StringLiteral", Of: ir.Object},
			ir.Property{Of: ir.Union, Optional: true},
			true,
		},
		{
			"?. in place",
			ir.ViewContract{Kind: ir.ViewScalar, Name: "number", Of: ir.Number},
			ir.Property{Of: ir.Number, Optional: true},
			true,
		},
		{
			"absent through a union without undefined",
			ir.ViewContract{Kind: ir.ViewUnion, Name: "Identifier | StringLiteral", Of: ir.Object},
			ir.Property{Of: ir.Union, Absent: true},
			false,
		},
		{
			"absent in place",
			ir.ViewContract{Kind: ir.ViewObject, Name: "Identifier", Of: ir.Object},
			ir.Property{Of: ir.Object, Absent: true},
			false,
		},
		{
			"?. of a callable",
			ir.ViewContract{Kind: ir.ViewCallable, Name: "() => void", Of: ir.Closure, ProducerCertified: true},
			ir.Property{Of: ir.Closure, Optional: true},
			false,
		},
		{
			"absent callable",
			ir.ViewContract{Kind: ir.ViewUnion, Name: "(() => void) | undefined", Of: ir.Closure, Undefined: true},
			ir.Property{Of: ir.Closure, Absent: true},
			false,
		},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			read := testCase.read
			read.Object = ir.Null{}
			read.Name = "name"
			read.View = "declaration.name"
			read.ViewWhere = "fixture.ts:1:1"
			read.ViewType = testCase.contract.Name
			read.ViewTypeId = 7
			read.ViewReceiverTypeId = 3
			program := &ir.Program{
				ViewContracts:     []ir.ViewContract{testCase.contract},
				ViewContractTypes: map[int]ir.ViewContractId{7: 1},
				CheckedFields:     map[string]bool{ir.CheckedFieldKey(3, "name"): true},
				Main:              []ir.Statement{ir.Evaluate{Value: read}},
			}
			unemittableCheckedViewReadError := unemittableCheckedViewRead(program)
			var notYet *NotYet
			if testCase.emitted && unemittableCheckedViewReadError != nil {
				test.Fatalf("want the read handed to emission, got %v", unemittableCheckedViewReadError)
			}
			if !testCase.emitted &&
				(!errors.As(unemittableCheckedViewReadError, &notYet) || notYet.Where != "fixture.ts:1:1") {
				test.Fatalf("want a NotYet at the read, got %v", unemittableCheckedViewReadError)
			}
		})
	}
}
