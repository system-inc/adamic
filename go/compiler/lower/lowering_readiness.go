package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/load"
)

// Literal placeholder initializers reserve the existing uninitialized slot.
// An outer type annotation, as in scanner.ts Script_Extensions, carries no value.
func (lowering *lowering) uninitializedInitializer(node *ast.Node) bool {
	if node == nil {
		return false
	}
	asserted := ast.SkipParentheses(node)
	for asserted.Kind == ast.KindAsExpression {
		asserted = ast.SkipParentheses(asserted.AsAsExpression().Expression)
	}
	if asserted.Kind != ast.KindNonNullExpression {
		return false
	}
	operand := ast.SkipParentheses(asserted.AsNonNullExpression().Expression)
	if operand.Kind == ast.KindNullKeyword {
		return true
	}
	if operand.Kind != ast.KindIdentifier || operand.Text() != "undefined" {
		return false
	}
	symbol := lowering.symbol(operand)
	if symbol == nil || len(symbol.Declarations()) == 0 {
		return true
	}
	return load.IsLibrary(ast.GetSourceFileOfNode(symbol.Declarations()[0]))
}

func (lowering *lowering) uninitializedDeclaration(node *ast.Node) bool {
	switch node.Kind {
	case ast.KindVariableDeclaration:
		return node.AsVariableDeclaration().ExclamationToken != nil ||
			lowering.uninitializedInitializer(node.AsVariableDeclaration().Initializer)
	case ast.KindPropertyDeclaration:
		return node.PostfixToken() != nil && node.PostfixToken().Kind == ast.KindExclamationToken ||
			lowering.uninitializedInitializer(node.AsPropertyDeclaration().Initializer)
	}
	return false
}

// TypeScript assertions are eager checks, including in storage initializers.
func (lowering *lowering) lazyAssertionInitializer(node *ast.Node) bool {
	return assertionInitializer(node) && !lowering.checkedAssertionSource(node)
}
