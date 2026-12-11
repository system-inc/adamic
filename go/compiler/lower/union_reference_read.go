package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// mapSentinelSite and setSentinelSite are the sites checkUnionReferenceReads' graph gives a Map and
// a Set where each is made, apart from every allocation site.
const (
	mapSentinelSite = -1
	setSentinelSite = -2
)

type unionReferenceRead struct {
	node     *ast.Node
	receiver ir.Read
	name     string
	message  string
	byKind   map[int]ir.Type
	set      bool
}

// unionReferenceKind is the heap kind a checked read tests for each representation it admits.
// A closure isn't one: an object literal's method member is stored as a Closure too, and native
// read it back through the union with a null environment (Language's must on #bjv781r, measured
// as J-2s53swt), so a member holding a function keeps the NotYet until a method member read as a
// value is proven (#e9e3v2c).
func unionReferenceKind(of ir.Type) (int, string, bool) {
	switch of {
	case ir.String:
		return ir.UnknownString, "string", true
	case ir.Map:
		return ir.UnknownCollection, "map", true
	}
	if of.IsTypedArray() {
		return ir.UnknownTypedArray, "typed_array", true
	}
	return 0, "", false
}

// acceptsStorage judges the allocation's field, not the type a cast gives the
// receiver. Map and Set additionally need a closed producer proof.
//
// It judges the literal's initial value and never a later write, on purpose: a slot's
// representation is fixed by its literal's layout, and every write through a wider type goes
// through a checked view, so a later write can't leave another representation in the slot
// (Lower's read on #bjv781r).
func (read unionReferenceRead) acceptsStorage(graph *allocationFlowGraph, value ir.Expression) bool {
	stored := value.Type()
	kind, _, known := unionReferenceKind(stored)
	if !known || read.byKind[kind] != stored {
		return false
	}
	if stored != ir.Map {
		return true
	}
	reach := graph.ReachingAllocations(value)
	want := mapSentinelSite
	if read.set {
		want = setSentinelSite
	}
	return !reach.Unknown && len(reach.Sites) == 1 && reach.Sites[0] == want
}
