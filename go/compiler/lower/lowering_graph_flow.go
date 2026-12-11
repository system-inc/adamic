package lower

import (
	"slices"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// argumentTypeIds is argumentTypeID of each argument of a call, in order.
func (lowering *lowering) argumentTypeIds(arguments []*ast.Node) []int {
	ids := make([]int, len(arguments))
	for index, argument := range arguments {
		ids[index] = lowering.argumentTypeId(argument)
	}
	return ids
}

// argumentTypeId numbers an argument's types in argumentTypes, from 1: its own, the slot it's passed into
// and any view a caller names. It's 0 for a spread, which graphFlows follows whatever it holds. The slot
// can hold more than the value's own type says: a { n: undefined } passed as a { n: Node | undefined } can
// be written a graph pointer. The number is lowering's own, never the checker's id, which the checker hands
// out lazily, so the same program numbers the same however its cycle finder asked (#x490w4a).
func (lowering *lowering) argumentTypeId(argument *ast.Node, views ...*checker.Type) int {
	if argument == nil || argument.Kind == ast.KindSpreadElement {
		return 0
	}
	proven := lowering.concrete(lowering.checker.GetTypeAtLocation(argument))
	if proven == nil {
		return 0
	}
	kept := []*checker.Type{proven}
	keep := func(each *checker.Type) {
		if each != nil && !slices.Contains(kept, each) {
			kept = append(kept, each)
		}
	}
	if slot := lowering.slotType(argument); slot != nil {
		keep(lowering.concrete(slot))
	}
	for _, view := range views {
		if view != nil {
			keep(lowering.concrete(view))
		}
	}
	lowering.argumentTypes = append(lowering.argumentTypes, kept)
	return len(lowering.argumentTypes)
}
