package lower

import "github.com/microsoft/TypeScript/tsc/shim/ast"

func kindSetFalse(node *ast.Node) bool {
	return node.Kind == ast.KindReturnStatement &&
		node.AsReturnStatement().Expression != nil &&
		ast.SkipParentheses(node.AsReturnStatement().Expression).Kind == ast.KindFalseKeyword
}
