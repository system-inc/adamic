package lower

import (
	"math"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// optionalScalarRead is node's use of read, its ?. read of a field stored as of, a number or a boolean.
func (lowering *lowering) optionalScalarRead(node *ast.Node, read ir.Expression, of ir.Type) ir.Expression {
	if lowering.acceptsUndefined(node) || optionalScalarObserved(node) {
		return read
	}
	if of == ir.Number && bitwiseOperand(node) {
		return ir.Coalesce{Value: read, Fallback: ir.NumberConstant{Value: math.NaN()}, Of: ir.Number}
	}
	message := optionalScalarAbsent + ": " + sourceExpression(node)
	return ir.Coalesce{Value: read, Panic: ir.StringConstant{Index: lowering.constant(message)}, Of: of}
}
