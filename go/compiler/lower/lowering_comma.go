package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
)

func (lowering *lowering) comma(node *ast.Node) (ir.Expression, error) {
	binary := node.AsBinaryExpression()
	left, discardedValueError := lowering.discardedValue(binary.Left)
	if discardedValueError != nil {
		return nil, discardedValueError
	}
	right, expressionError := lowering.expression(binary.Right)
	if expressionError != nil {
		return nil, expressionError
	}
	return ir.Comma{Left: left, Right: right}, nil
}

// discardedValue accepts the effects already lowered as statements too: writes, increments,
// console calls and void calls. The discarded value never needs storage.
func (lowering *lowering) discardedValue(node *ast.Node) (ir.Expression, error) {
	lowering.inspectorRecordBuiltUse(node)
	// A postfix update whose value is discarded is the increment alone: its value would be the old one held in
	// postfix's helper, which nothing reads, so it tries the statement first and keeps the cheaper lowering
	// (#f3n0gyp). Only where the statement can't lower does it take the expression's road and its stop.
	if ast.SkipParentheses(node).Kind == ast.KindPostfixUnaryExpression {
		if statements, expressionStatementError := lowering.expressionStatement(node); expressionStatementError == nil {
			return lowering.discardedEffects(statements), nil
		}
	}
	value, expressionError := lowering.expression(node)
	if expressionError == nil {
		return value, nil
	}
	statements, statementError := lowering.expressionStatement(node)
	if statementError != nil {
		return nil, expressionError
	}
	return lowering.discardedEffects(statements), nil
}

// discardedEffects is statements as a value nothing reads: every local they write is marked as written by an
// expression, and the value is undefined.
func (lowering *lowering) discardedEffects(statements []ir.Statement) ir.Expression {
	walk(statements, func(node any) bool {
		if assign, ok := node.(ir.Assign); ok {
			lowering.result.Locals[assign.Local].ExpressionAssigned = true
		}
		if declare, ok := node.(ir.Declare); ok {
			lowering.result.Locals[declare.Local].ExpressionAssigned = true
		}
		return true
	})
	return ir.Effects{Body: statements, Result: ir.Undefined{}}
}
