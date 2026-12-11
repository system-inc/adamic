package lower

import "github.com/microsoft/TypeScript/tsc/shim/ast"

// Both module and namespace enums participate in the same initialization graph.
func (lowering *lowering) namespaceRuntimeEnum(node *ast.Node) *ast.Node {
	declaration := lowering.enumObject(node)
	if declaration == nil || ast.HasSyntacticModifier(declaration, ast.ModifierFlagsConst) {
		return nil
	}
	return declaration
}
