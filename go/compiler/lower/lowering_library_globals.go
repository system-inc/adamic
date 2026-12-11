package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// These globals have stable identity. Their overloaded call signatures, prototypes and static
// properties are not ordinary closure or object fields, so values currently admit only equality
// and typeof. Calls still use the existing built-in dispatch, which does not read a global value.
func (lowering *lowering) libraryGlobalValue(node *ast.Node) (ir.Expression, bool, error) {
	for _, name := range []string{"Object", "Array", "String", "Number", "JSON", "Map", "Set"} {
		if !lowering.isLibraryGlobal(node, name) {
			continue
		}
		parent := node.Parent
		for parent != nil && parent.Kind == ast.KindParenthesizedExpression {
			parent = parent.Parent
		}
		if parent != nil && parent.Kind == ast.KindTypeOfExpression {
			return ir.LibraryGlobal{Name: name}, true, nil
		}
		if parent != nil && parent.Kind == ast.KindBinaryExpression {
			operator := parent.AsBinaryExpression().OperatorToken.Kind
			if operator == ast.KindEqualsEqualsEqualsToken || operator == ast.KindExclamationEqualsEqualsToken {
				return ir.LibraryGlobal{Name: name}, true, nil
			}
		}
		return nil, true, lowering.notYet(node, name+
			" as a value outside equality or typeof (overloaded calls and static properties need their own representation)")
	}
	return nil, false, nil
}
