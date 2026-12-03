package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// graphUnplannedSite is one allocation the graph plan can't hold whole: where, and what it is.
type graphUnplannedSite struct {
	node *ast.Node
	what string
}

// unplannedAllocation records an allocation the graph plan can't hold whole, unless its element is
// cycleInert: no value it holds can lead back to it. An element type the caller couldn't name is
// recorded, failing closed. Only a record's entries is recorded now: the plan adopts its [key, value]
// pairs only through the entries array, so a pair read out and stored alone stays counted and leaks a
// cycle through it (Memory's e3 on #y7wexf5, 7 of 16 freed). #dps0kp6 plans pairs by their tuple type.
func (lowering *lowering) unplannedAllocation(node *ast.Node, element *checker.Type, what string) {
	if element == nil || !lowering.cycleInert(element, map[*checker.Type]bool{}) {
		lowering.graphUnplanned = append(lowering.graphUnplanned, graphUnplannedSite{node: node, what: what})
	}
}

// cycleInert reports whether no value of a type can hold anything a cycle could return through: a
// primitive (interfaceScalar's string, number or boolean, literals included), or an array or tuple, or
// a union of them, whose elements are all cycle-inert. tsc's string[] values, as executeCommandLine.ts's
// Object.entries reads them, hold only strings. A type met again while walking is taken as inert where
// it was first met, since a type whose every member is inert can't hold anything else.
func (lowering *lowering) cycleInert(proven *checker.Type, seen map[*checker.Type]bool) bool {
	proven = lowering.concrete(proven)
	if seen[proven] {
		return true
	}
	seen[proven] = true
	switch {
	case interfaceScalar(proven):
		return true
	case proven.Flags()&checker.TypeFlagsUnion != 0:
		for _, member := range proven.Types() {
			if !lowering.cycleInert(member, seen) {
				return false
			}
		}
		return true
	case lowering.isArrayType(proven) || checker.IsTupleType(proven):
		for _, element := range lowering.checker.GetTypeArguments(proven) {
			if !lowering.cycleInert(element, seen) {
				return false
			}
		}
		return true
	}
	return false
}
