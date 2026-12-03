package ir

import (
	"reflect"
	"testing"
)

func TestArgumentLayouts(test *testing.T) {
	test.Parallel()
	program := Program{
		Locals: []Local{{Type: Number}, {Type: MaybeNumber}, {Type: Array}},
		Functions: []Function{
			{Closure: true, Parameters: []int{0}},
			{Closure: true, Parameters: []int{0, 1}},
			{Closure: true, Parameters: []int{2}, RestElement: Number},
			{Closure: true, ReadsArguments: true},
		},
		FunctionTypeTargets: map[int][]int{1: {0, 1}, 2: {0, 2}, 3: {0, 3}, 4: {}},
	}
	program.PrepareArgumentSlots()
	optional := program.ClosureArgumentLayout(CallClosure{FunctionType: 1})
	if optional.Count || len(optional.Fixed) != 2 || optional.Fixed[1] != MaybeNumber {
		test.Fatalf("optional layout: %+v", optional)
	}
	rest := program.ClosureArgumentLayout(CallClosure{FunctionType: 2})
	if !rest.Count || len(rest.Rest) != 1 || rest.Rest[0].Start != 0 {
		test.Fatalf("mixed fixed/rest layout: %+v", rest)
	}
	reader := program.ClosureArgumentLayout(CallClosure{FunctionType: 3})
	if !reader.Count || program.RestArgumentSlots[rest.Rest[0]] < program.FixedArgumentSlots {
		test.Fatalf("reader layout: %+v", reader)
	}
	if program.ClosureArgumentLayout(CallClosure{FunctionType: 4}).Count {
		test.Fatal("a proven empty type has no reader")
	}
	unknown := program.ClosureArgumentLayout(CallClosure{Closure: Read{Local: 0}})
	if !unknown.Count {
		test.Fatal("unknown type must include the program's reader")
	}
	bounded := program.ClosureArgumentLayout(CallClosure{Closure: MakeClosure{Function: 0}})
	if bounded.Count {
		test.Fatal("a bounded unrelated function must not inherit a count")
	}
	// ClosureArgumentSlots reads the same targets as the layout, without the count, and says when they're every
	// function because nothing bounds them (#wzr4atz).
	for _, call := range []CallClosure{
		{FunctionType: 1},
		{FunctionType: 2},
		{FunctionType: 3},
		{FunctionType: 4},
		{Closure: Read{Local: 0}},
		{Closure: MakeClosure{Function: 0}},
	} {
		slots, unknown := program.ClosureArgumentSlots(call)
		layout := program.ClosureArgumentLayout(call)
		layout.Count = false
		if !reflect.DeepEqual(slots, layout) {
			test.Fatalf("%+v: slots %+v, layout %+v", call, slots, layout)
		}
		if _, isRead := call.Closure.(Read); unknown != isRead {
			test.Fatalf("%+v: unknown %v", call, unknown)
		}
	}
}
