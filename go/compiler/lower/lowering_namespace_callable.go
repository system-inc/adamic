package lower

import "github.com/microsoft/TypeScript/tsc/shim/ast"

func (lowering *lowering) namespaceMergedFunction(node *ast.Node) bool {
	symbol := lowering.symbol(node)
	if symbol == nil || lowering.namespaceDeclaration(node) == nil {
		return false
	}
	for _, declaration := range symbol.Declarations() {
		if declaration.Kind == ast.KindFunctionDeclaration {
			return true
		}
	}
	return false
}

// A closure represents the callable identity, but has no attached object storage.
// Only uses that cannot observe that omitted container are admitted.
func (lowering *lowering) callableNamespaceUse(node *ast.Node) bool {
	if lowering.nodeLibraryMember(node) == "node:fs.realpathSync" {
		if node.Parent != nil && lowering.nodeRealpathNative(node.Parent) {
			return true
		}
		return lowering.nodeRealpathReferenceRefusal(node) == nil
	}
	if name := lowering.nodeTimerValueName(node); name != "" {
		return lowering.nodeTimerValueRefusal(node, name) == nil
	}
	if called(node) {
		return true
	}
	use := node
	for use.Parent != nil && use.Parent.Kind == ast.KindParenthesizedExpression {
		use = use.Parent
	}
	parent := use.Parent
	if parent == nil {
		return false
	}
	if parent.Kind == ast.KindTypeOfExpression {
		return true
	}
	if parent.Kind == ast.KindPropertyAccessExpression &&
		parent.Expression() == use &&
		lowering.namespaceMember(parent) {
		return true
	}
	if parent.Kind == ast.KindBinaryExpression {
		binary := parent.AsBinaryExpression()
		if binary.OperatorToken.Kind == ast.KindEqualsEqualsEqualsToken ||
			binary.OperatorToken.Kind == ast.KindExclamationEqualsEqualsToken {
			return lowering.namespaceFixedFunction(binary.Left) && lowering.namespaceFixedFunction(binary.Right)
		}
	}
	return false
}

func (lowering *lowering) namespaceFixedFunction(node *ast.Node) bool {
	unwrapped := ast.SkipParentheses(node)
	if unwrapped.Kind != ast.KindIdentifier && unwrapped.Kind != ast.KindPropertyAccessExpression {
		return false
	}
	symbol := lowering.symbol(unwrapped)
	if symbol == nil {
		return false
	}
	for _, declaration := range symbol.Declarations() {
		if declaration.Kind == ast.KindFunctionDeclaration &&
			(declaration.Parent.Kind == ast.KindModuleBlock || lowering.namespaceMergedFunction(unwrapped)) {
			return true
		}
	}
	return false
}

func callableNamespaceIntrinsic(name string) bool {
	switch name {
	case "name", "length", "prototype", "caller", "arguments", "call", "apply", "bind", "toString":
		return true
	}
	return false
}
