package lower

import "github.com/microsoft/TypeScript/tsc/shim/ast"

func logicalAssignment(kind ast.Kind) bool {
	return kind == ast.KindBarBarEqualsToken ||
		kind == ast.KindAmpersandAmpersandEqualsToken ||
		kind == ast.KindQuestionQuestionEqualsToken
}
