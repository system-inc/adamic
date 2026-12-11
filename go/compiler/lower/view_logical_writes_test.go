package lower

import (
	"errors"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// viewLogicalWrite is a program whose one statement is viewed.count &&= 7 through a view that checks
// count, with the computed key and the optional field the refusal still holds back left to its caller.
func viewLogicalWrite(key ir.Expression, absent bool) *lowering {
	object := ir.Read{Local: 0, Of: ir.Object}
	assignment := ir.LogicalAssignment{
		Operator: "&&=",
		Of:       ir.Number,
		Read:     ir.Property{Object: object, Name: "count", Of: ir.Number, Absent: absent},
		Write: ir.SetProperty{
			Object:             object,
			Name:               "count",
			Value:              ir.NumberConstant{Value: 7},
			ViewReceiverTypeId: 7,
		},
	}
	if key != nil {
		assignment.Key, assignment.KeyNames = key, []string{"count"}
		assignment.Read = ir.Property{Object: object, Of: ir.Number, Absent: true}
		assignment.Write = ir.SetProperty{Object: object, Value: ir.NumberConstant{Value: 7}, ViewReceiverTypeId: 7}
	}
	return &lowering{result: &ir.Program{
		Source:        "main.a",
		Locals:        []ir.Local{{Name: "viewed", Type: ir.Object}, {Name: "key", Type: ir.String}},
		CheckedFields: ir.SortedMap[string, bool]{ir.CheckedFieldKey(7, "count"): true},
		Main:          []ir.Statement{ir.Evaluate{Value: assignment}},
	}}
}

// A logical assignment through a checked view by a computed key is refused even when its write records
// no site: the refusal asks CheckedField of each name the key can be first, and the site only places it.
// Mutant: skipping writes whose Site is 0 lowers this one.
func TestViewLogicalWriteWithoutASiteIsRefused(test *testing.T) {
	test.Parallel()
	var refused *Refused
	if checkViewLogicalWritesError := viewLogicalWrite(
		ir.Read{Local: 1, Of: ir.String},
		false,
	).checkViewLogicalWrites(); !errors.As(checkViewLogicalWritesError, &refused) {
		test.Fatalf("want a refusal, got %v", checkViewLogicalWritesError)
	}
	if refused.Where != "main.a" || refused.What != "a logical assignment through a checked view" {
		test.Fatalf("refused at %q with %q", refused.Where, refused.What)
	}
}

// By name, a logical assignment through a checked view lowers, since both emitters read and write it as
// a plain read and = through the view do, and an optional field is still refused, since the checked read
// has no form for one. Mutants: dropping the early return lowers neither, and dropping its Absent test
// lowers both.
func TestViewLogicalWriteByNameLowersUnlessOptional(test *testing.T) {
	test.Parallel()
	if checkViewLogicalWritesError := viewLogicalWrite(
		nil,
		false,
	).checkViewLogicalWrites(); checkViewLogicalWritesError != nil {
		test.Fatalf("a required field by name: want it lowered, got %v", checkViewLogicalWritesError)
	}
	var refused *Refused
	if checkViewLogicalWritesError := viewLogicalWrite(
		nil,
		true,
	).checkViewLogicalWrites(); !errors.As(checkViewLogicalWritesError, &refused) {
		test.Fatalf("an optional field: want a refusal, got %v", checkViewLogicalWritesError)
	}
}
