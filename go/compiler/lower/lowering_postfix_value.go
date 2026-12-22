package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// postfix lowers the value of x++ or x-- on a numeric local: the old value, held in a temporary, with the
// write of old plus or minus one done before anything after it, even when a loop test then fails (`while
// (pos-- > 0)` leaves pos at -1). Numeric locals only; any other target keeps its stop (Adamic on #bbssdcy,
// family 102, #f3n0gyp).
func (lowering *lowering) postfix(node *ast.Node) (ir.Expression, error) {
	return lowering.updateValue(node, node.AsPostfixUnaryExpression().Operand, "postfix")
}

// updateValue lowers the value of an update on a numeric local, prefix or postfix, as an immediately called
// helper, which makes the write and the read one expression: capturing the local carries its cell, so the
// caller observes the write. A prefix update's value is the local after its increment; a postfix one's is the
// old value, read and held before the increment. The two differ only in that order, so one helper keeps them
// from drifting apart (Compiler's should on #f3n0gyp).
func (lowering *lowering) updateValue(node, written *ast.Node, form string) (ir.Expression, error) {
	operand := ast.SkipParentheses(written)
	if !ast.IsIdentifier(operand) {
		return nil, lowering.notYet(node, "a "+form+" update value whose target is not a plain name")
	}
	local, known := lowering.local(operand)
	if !known || lowering.result.Locals[local].Type != ir.Number &&
		!(lowering.unsetLets[local] && lowering.result.Locals[local].Type == ir.MaybeNumber) {
		return nil, lowering.notYet(node, "a "+form+" update value whose name is not stored as a number")
	}
	index := len(lowering.result.Functions)
	lowering.result.Functions = append(
		lowering.result.Functions,
		ir.Function{Name: form + "_update", Closure: true, Returns: ir.Number},
	)
	outerIndex := lowering.functionIndex
	lowering.functionIndex = index
	lowering.closures = append(lowering.closures, index)
	var body []ir.Statement
	var value ir.Expression
	var updateError error
	held := -1
	if form == "postfix" {
		if value, updateError = lowering.expression(operand); updateError == nil {
			held = len(lowering.result.Locals)
			lowering.result.Locals = append(
				lowering.result.Locals,
				ir.Local{Name: "postfix_old", Type: ir.Number, Function: index},
			)
			body, updateError = lowering.increment(node)
		}
	} else if body, updateError = lowering.increment(node); updateError == nil {
		value, updateError = lowering.expression(operand)
	}
	lowering.closures = lowering.closures[:len(lowering.closures)-1]
	lowering.functionIndex = outerIndex
	if updateError != nil {
		return nil, updateError
	}
	if value.Type() != ir.Number {
		return nil, lowering.notYet(node, "a "+form+" update of a non-number")
	}
	if held >= 0 {
		body = append([]ir.Statement{ir.Declare{Local: held, Value: value}}, body...)
		value = ir.Read{Local: held, Of: ir.Number}
	}
	lowering.result.Functions[index].Body = append(body, ir.Return{Value: value})
	return ir.CallClosure{Closure: ir.MakeClosure{Function: index}, Returns: ir.Number}, nil
}
