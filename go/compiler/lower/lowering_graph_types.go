package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// graphAllocation preserves both the allocation's concrete type and its contextual
// view. Ownership is selected only after the whole program's cycle proof runs.
func (lowering *lowering) graphAllocation(value ir.Expression, node *ast.Node) ir.Expression {
	own := lowering.concrete(lowering.checker.GetTypeAtLocation(node))
	ids := []int{lowering.cycleTypeId(own)}
	// Fresh literal identities may change across checker queries. The variable's
	// widened allocation view is stable and is the type the cycle finder visits.
	if node.Parent != nil && node.Parent.Kind == ast.KindVariableDeclaration && node.Parent.Name() != nil {
		ids = append(
			ids,
			lowering.cycleTypeId(lowering.concrete(lowering.checker.GetTypeAtLocation(node.Parent.Name()))),
		)
	}
	contextual := lowering.slotType(node)
	if contextual != nil {
		ids = append(ids, lowering.cycleTypeId(lowering.concrete(contextual)))
	}
	switch value := value.(type) {
	case ir.BoundClosure:
		value.GraphTypes = ids
		return value
	case ir.ObjectLiteral:
		if value.Record {
			lowering.graphDynamicSite = node
		}
		lowering.noteBuiltType(ids[0], own, contextual)
		value.GraphTypes = ids
		return value
	case ir.ArrayLiteral:
		value.GraphTypes = ids
		return value
	case ir.MapNew:
		value.GraphTypes = ids
		return value
	case ir.SetNew:
		value.GraphTypes = ids
		return value
	case ir.ArrayMap:
		value.GraphTypes = ids
		return value
	case ir.ArrayFrom:
		value.GraphTypes = ids
		return value
	case ir.ArrayFill:
		value.GraphTypes = ids
		return value
	case ir.ArraySplice:
		value.GraphTypes = ids
		return value
	case ir.ArrayConcat:
		value.GraphTypes = ids
		return value
	case ir.MapEntries:
		value.GraphTypes = ids
		return value
	case ir.ArraySlice:
		value.GraphTypes = ids
		return value
	case ir.MapKeys:
		value.GraphTypes = ids
		return value
	case ir.MapValues:
		value.GraphTypes = ids
		return value
	case ir.SetValues:
		value.GraphTypes = ids
		return value
	case ir.ArrayVisit:
		value.GraphTypes = ids
		return value
	default:
		// Every other expression allocates nothing graph types label here.
	}
	return value
}

// cycleTypeId keeps the checker's allocation identity unchanged. The optional
// capture lets differential tests resolve even transient allocation types.
func (lowering *lowering) cycleTypeId(proven *checker.Type) int {
	id := int(proven.Id())
	if lowering.cycleTypes != nil {
		lowering.cycleTypes[id] = proven
	}
	return id
}
