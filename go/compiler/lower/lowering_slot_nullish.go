package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// slotNullish preserves the value's static nullish contract after its checker
// type is erased. Boxed references already distinguish null from undefined.
func (lowering *lowering) slotNullish(proven *checker.Type, of ir.Type) ir.Type {
	switch of {
	case ir.Object, ir.Array, ir.Map, ir.Closure, ir.Promise, ir.Uint8Array, ir.Int32Array, ir.Float64Array,
		ir.Uint16Array, ir.Generator, ir.WeakCollection:
	default:
		return 0
	}
	if proven == nil {
		return 0
	}
	concrete := lowering.concrete(proven)
	null, undefined := lowering.includesNull(concrete), lowering.includesUndefined(concrete)
	if null && undefined {
		// Invariant: representation holds a type with both null and undefined as a boxed Union (#7yt238q), so no
		// bare-pointer representation of a slot ever admits both.
		panic(
			"lower: compiler bug: a bare-pointer write admits both null and undefined, which representation boxes as a Union since #7yt238q",
		)
	}
	if null {
		return ir.NullRepresentation
	}
	if undefined {
		return ir.UndefinedRepresentation
	}
	return 0
}

// fieldNullish reads the written expression, or a shorthand property's inferred
// value type, so a narrowed value keeps its non-nullable write. Synthetic literal
// values need no node.
func (lowering *lowering) fieldNullish(node *ast.Node, value ir.Expression) ir.Type {
	if node == nil || value == nil {
		return 0
	}
	written := node
	if node.Kind == ast.KindPropertyAssignment {
		written = node.AsPropertyAssignment().Initializer
	}

	return lowering.slotNullish(lowering.checker.GetTypeAtLocation(written), value.Type())
}
