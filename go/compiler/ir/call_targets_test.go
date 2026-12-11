package ir_test

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
)

func TestCallTargetsIncludeEveryDescendant(test *testing.T) {
	test.Parallel()
	source, loadError := load.Load([]string{"testdata/call_targets.a"})
	if loadError != nil {
		test.Fatal(loadError)
	}
	program, lowerError := lower.Lower(context.Background(), source)
	if lowerError != nil {
		test.Fatal(lowerError)
	}
	var base ir.Class
	for _, class := range program.Classes {
		if class.Name == "Base" {
			base = class
		}
	}
	if len(base.Methods) != 1 {
		test.Fatalf("Base methods: %v", base.Methods)
	}
	targets := program.CallTargets(ir.Call{Function: base.Methods[0], Virtual: 1})
	for _, class := range program.Classes {
		if len(class.Methods) == 1 && !slices.Contains(targets, class.Methods[0]) {
			test.Errorf("missing %s override %d in %v", class.Name, class.Methods[0], targets)
		}
	}
	if len(targets) != 4 {
		test.Fatalf("want four implementations, got %v", targets)
	}
	if got := program.CallTargets(ir.Call{Function: base.Methods[0]}); !reflect.DeepEqual(got, []int{base.Methods[0]}) {
		test.Fatal(got)
	}
	for _, local := range program.Locals {
		if local.Name == "fixed" && local.ConstantClosure == 0 {
			test.Error("const literal lost target proof")
		}
		if (local.Name == "mutable" || local.Name == "namedBinding") && local.ConstantClosure != 0 {
			test.Error("nonliteral or let binding incorrectly bounded")
		}
	}
}

func TestClosureTargetsBoundOnlyProvenValues(test *testing.T) {
	test.Parallel()
	program := &ir.Program{
		Locals:    []ir.Local{{ConstantClosure: 2}, {}, {NestedFunction: 2}},
		Functions: []ir.Function{{MayThrow: true}, {}},
	}
	literal := ir.MakeClosure{Function: 1}
	calls := []ir.Expression{
		ir.CallClosure{Closure: literal},
		ir.ArrayMap{Callback: literal},
		ir.ArrayVisit{Callback: literal},
		ir.ArrayReduce{Callback: literal},
		ir.ArrayFrom{Callback: literal},
		ir.MapForEach{Callback: literal},
		ir.ArraySort{Callback: literal},
		ir.ArraySort{Comparator: 1},
		ir.CallClosure{Closure: ir.Read{Local: 0}},
		ir.ArrayVisit{Callback: ir.Read{Local: 2}},
	}
	for _, call := range calls {
		got := program.ClosureTargets(call)
		if got.Unknown || !reflect.DeepEqual(got.Functions, []int{1}) {
			test.Errorf("%T: %v", call, got)
		}
		if program.ClosureMayThrow(call) {
			test.Errorf("%T: unrelated throw spoiled bounded target", call)
		}
	}
	unknown := []ir.Expression{
		ir.Read{Local: 1},
		ir.Property{Of: ir.Closure},
		ir.Call{Returns: ir.Closure},
		ir.Conditional{WhenTrue: literal, WhenNot: literal},
	}
	for _, value := range unknown {
		call := ir.CallClosure{Closure: value}
		if !program.ClosureTargets(call).Unknown {
			test.Errorf("%T bounded without proof", value)
		}
		if !program.ClosureMayThrow(call) {
			test.Errorf("%T: Unknown failed to include throwing function", value)
		}
	}
}
