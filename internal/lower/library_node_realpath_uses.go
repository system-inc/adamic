package lower

import "github.com/microsoft/TypeScript/tsc/shim/ast"

func realpathParent(node *ast.Node) *ast.Node {
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	return outer
}

// truthinessOperand says whether node's value is only tested for truth: an if, while, do or for
// condition, a conditional's test, a ! operand, or an && or || operand of one of those. realpath's
// uses and stdout handle's setBlocking (stdoutHandleSetBlockingRefusal) both ask it.
func truthinessOperand(written *ast.Node) bool {
	node := realpathParent(written)
	parent := node.Parent
	if parent == nil {
		return false
	}
	if parent.Kind == ast.KindPrefixUnaryExpression &&
		parent.AsPrefixUnaryExpression().Operator == ast.KindExclamationToken {
		return true
	}
	switch parent.Kind {
	case ast.KindIfStatement:
		return parent.AsIfStatement().Expression == node
	case ast.KindWhileStatement:
		return parent.AsWhileStatement().Expression == node
	case ast.KindDoStatement:
		return parent.AsDoStatement().Expression == node
	case ast.KindForStatement:
		return parent.AsForStatement().Condition == node
	case ast.KindConditionalExpression:
		return parent.AsConditionalExpression().Condition == node
	case ast.KindBinaryExpression:
		operator := parent.AsBinaryExpression().OperatorToken.Kind
		return (operator == ast.KindAmpersandAmpersandToken || operator == ast.KindBarBarToken) &&
			truthinessOperand(parent)
	}
	return false
}

func realpathUseName(written *ast.Node) string {
	node := realpathParent(written)
	parent := node.Parent
	if parent == nil {
		return "escapes its binding"
	}
	switch parent.Kind {
	case ast.KindCallExpression:
		return "is passed as an argument"
	case ast.KindReturnStatement:
		return "is returned"
	case ast.KindPropertyAccessExpression:
		return "reads ." + parent.Name().Text()
	case ast.KindElementAccessExpression:
		return "reads a computed member"
	case ast.KindPropertyAssignment, ast.KindShorthandPropertyAssignment:
		return "is stored in an object"
	case ast.KindArrayLiteralExpression:
		return "is stored in an array"
	case ast.KindVariableDeclaration:
		return "is stored in another binding"
	case ast.KindExportSpecifier, ast.KindExportAssignment:
		return "is exported"
	}
	return "appears in " + parent.Kind.String()
}
