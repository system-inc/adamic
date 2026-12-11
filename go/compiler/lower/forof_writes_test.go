package lower

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// A for-of writes its binding, or each of its pattern's, on every step, and a catch writes its binding
// with what was thrown, with no Declare or Assign the flow graph collects. Where the body also
// assigns the binding, the graph saw only that assignment, so a reassigned loop variable was proven
// the literal it's reassigned and class_accessors read a getter as a plain field (Language's must on
// #p2n17c4: on main 9ac2dc52 the JavaScript backend printed undefined then 1, where Node prints 42
// then 1, and native panicked). Each such binding is now an unknown write. forof_writes.mutants.md
// names the edit that turns each back.

const forOfWritesBox = `class Box {
	get weight(): number {
		return 42;
	}
}
interface HasWeight {
	readonly weight: number;
}
`

// forOfWritesLower lowers source as main.ts and fails unless it lowers.
func forOfWritesLower(test *testing.T, source string) *ir.Program {
	test.Helper()
	program, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	if lowerSourceAsError != nil {
		test.Fatalf("lowering: %v", lowerSourceAsError)
	}
	return program
}

// forOfWritesReach is what the flow graph says the one local named name can hold.
func forOfWritesReach(test *testing.T, program *ir.Program, name string) ir.AllocationSet {
	test.Helper()
	local := -1
	for index, declared := range program.Locals {
		if declared.Name != name {
			continue
		}
		if local >= 0 {
			test.Fatalf("two locals are named %s", name)
		}
		local = index
	}
	if local < 0 {
		test.Fatalf("no local is named %s", name)
	}
	assignAllocationSites(program)
	return newAllocationFlowGraph(program).ReachingAllocations(ir.Read{Local: local, Of: program.Locals[local].Type})
}

// forOfWritesDispatched fails unless every read of weight in Main goes through the getter's
// dispatcher, never a plain field load, and at least one does.
func forOfWritesDispatched(test *testing.T, program *ir.Program) {
	test.Helper()
	dispatched := 0
	walk(program.Main, func(node any) bool {
		switch value := node.(type) {
		case ir.Property:
			if value.Name == "weight" {
				test.Errorf("Main reads weight as a plain field: %#v", value)
			}
		case ir.Call:
			for _, target := range program.CallTargets(value) {
				if target >= 0 &&
					target < len(program.Functions) &&
					program.Functions[target].Name == "property_get:weight" {
					dispatched++
				}
			}
		}
		return true
	})
	if dispatched == 0 {
		test.Error("Main reads weight through no getter dispatcher")
	}
}

// r1: a let binding reassigned in the loop's body is Unknown, so both reads of weight dispatch the
// getter. Mutant 1.
func TestForOfReassignedBindingIsUnknown(test *testing.T) {
	test.Parallel()
	program := forOfWritesLower(test, forOfWritesBox+`const items: HasWeight[] = [new Box()];
for (let item of items) {
	console.log(String(item.weight));
	item = { weight: 1 };
	console.log(String(item.weight));
}
`)
	reach := forOfWritesReach(test, program, "item")
	if !reach.Unknown || !slices.Contains(reach.Reasons, "a for-of binding takes each element") {
		test.Fatalf("reach is %+v, want Unknown for a for-of binding", reach)
	}
	forOfWritesDispatched(test, program)
}

// r2: the same through a pattern, each of whose locals the step writes. Mutant 1.
func TestForOfReassignedPatternBindingIsUnknown(test *testing.T) {
	test.Parallel()
	program := forOfWritesLower(test, forOfWritesBox+`const pairs: [HasWeight, number][] = [[new Box(), 0]];
for (let [item, index] of pairs) {
	console.log(String(item.weight + index));
	item = { weight: 1 };
	console.log(String(item.weight + index));
}
`)
	reach := forOfWritesReach(test, program, "item")
	if !reach.Unknown || !slices.Contains(reach.Reasons, "a for-of binding takes each element") {
		test.Fatalf("reach is %+v, want Unknown for a for-of pattern's binding", reach)
	}
	forOfWritesDispatched(test, program)
}

// r0: a const binding nothing reassigns was Unknown before, with no producer at all, and still
// lowers to the getter's dispatcher.
func TestForOfConstBindingStillDispatches(test *testing.T) {
	test.Parallel()
	program := forOfWritesLower(test, forOfWritesBox+`const items: Box[] = [new Box()];
for (const item of items) {
	console.log(String(item.weight));
}
`)
	if reach := forOfWritesReach(test, program, "item"); !reach.Unknown {
		test.Fatalf("reach is %+v, want Unknown", reach)
	}
	forOfWritesDispatched(test, program)
}

// A catch binding assigned in its block reaches what was thrown too, which the graph can't name. No
// source writes one today (lowering_assignments.go stops "assigning to what a catch caught"), so the pin is
// built as IR: without the catch's write, the graph would prove it the literal assigned. Mutant 2.
func TestCatchBindingAssignedIsUnknown(test *testing.T) {
	test.Parallel()
	program := &ir.Program{
		Locals: []ir.Local{{Name: "caught", Type: ir.Object, Function: -1}},
		Main: []ir.Statement{ir.Try{
			HasCatch:   true,
			CatchLocal: 0,
			Catch:      []ir.Statement{ir.Assign{Local: 0, Value: ir.ObjectLiteral{GraphTypes: []int{-1}}}},
		}},
	}
	reach := newAllocationFlowGraph(program).ReachingAllocations(ir.Read{Local: 0, Of: ir.Object})
	if !reach.Unknown || !slices.Contains(reach.Reasons, "a catch binding takes what was thrown") {
		test.Fatalf("reach is %+v, want Unknown for a catch binding", reach)
	}
}

// library_spread's plainSpreadSources asks the graph's one unknown check too. A spread of a for-of
// binding reassigned with a literal was proven plain by the literal alone, so a RegExp the loop hands
// it, through a view that may hold one, was copied as if its storage were own fields. It stops as
// coverage_regexp_view.a's spread through a parameter does. Mutant 3.
func TestForOfReassignedSpreadSourceIsNotPlain(test *testing.T) {
	test.Parallel()
	_, lowerSourceError := lowerSource(test, `interface Cursor { readonly lastIndex: number; }
const cursors: Cursor[] = [/a/g];
for(let cursor of cursors) {
    const result = { ...cursor };
    console.log(Object.keys(result).join(','));
    cursor = { lastIndex: 0 };
}
`)
	var refused *Refused
	if !errors.As(lowerSourceError, &refused) ||
		!strings.Contains(refused.What, "an object spread through a view that may hold library class RegExp") {
		test.Fatalf("got %v, want the library spread refusal", lowerSourceError)
	}
}

// The same as IR, straight at plainSpreadSources, so mutant 3 has a witness that doesn't depend on
// the program above lowering as far as checkLibrarySpreads: a for-of's binding the body assigns a
// literal isn't a plain spread source. Mutant 3.
func TestForOfReassignedBindingIsNoPlainSpreadSource(test *testing.T) {
	test.Parallel()
	program := &ir.Program{
		Locals: []ir.Local{{Name: "cursor", Type: ir.Object, Function: -1}},
		Main: []ir.Statement{ir.ForOf{
			Iterable: ir.ArrayLiteral{Element: ir.Object},
			Element:  ir.Object,
			Local:    0,
			Body:     []ir.Statement{ir.Assign{Local: 0, Value: ir.ObjectLiteral{}}},
		}},
	}
	if newAllocationFlowGraph(program).plainSpreadSources(
		ir.Read{Local: 0, Of: ir.Object},
		map[int]bool{},
		everyClassPlain,
	) {
		test.Fatal("a for-of binding reassigned with a literal is taken as a plain spread source")
	}
}

// collect's table of local-writing fields, flowLocalWrites, has exactly the rows local_uses.go's
// localFields classes as writes, and TestLocalFieldsClassifyEveryIntField holds that to go/compiler/ir,
// so an IR node that comes to write a local reds here until collect says how it takes it. Only
// Declare and Assign are sources, read by collect's own cases; every other write is unknown, with why.
func TestLocalWritesAreLocalFieldsWrites(test *testing.T) {
	test.Parallel()
	for field, classed := range localFields {
		if _, listed := flowLocalWrites[field]; classed.role == localWrite && !listed {
			test.Errorf(
				"localFields says %s writes a local, and flowLocalWrites doesn't say how collect takes it",
				field,
			)
		}
	}
	for field, why := range flowLocalWrites {
		if localFields[field].role != localWrite {
			test.Errorf("flowLocalWrites lists %s, which localFields doesn't class as a write", field)
		}
		source := field == "Declare.Local" || field == "Assign.Local"
		if source != (why == "") {
			test.Errorf(
				"flowLocalWrites takes %s as %q: only Declare and Assign are sources, every other write needs its reason",
				field,
				why,
			)
		}
	}
}
