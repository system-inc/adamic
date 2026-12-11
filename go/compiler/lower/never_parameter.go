package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// Adamic's scout ruling 1 applies Adamic.md#shapes.never-value-trap at both ends of a never
// parameter. A direct caller traps while evaluating the argument, so nothing
// reaches the Union slot. A read of that slot uses the same never-read trap.
// The dispatch supports are the contravariant-override refusal at
// class_inheritance.go:193 and :194 and the refusal of bivariant method
// parameter views in lowering_widening_sites.go.
func neverParameter(parameter *ast.Node, proven *checker.Type) bool {
	if parameter == nil ||
		parameter.Kind != ast.KindParameter ||
		proven == nil ||
		proven.Flags()&checker.TypeFlagsNever == 0 {
		return false
	}
	declared := parameter.AsParameterDeclaration()
	return ast.IsIdentifier(parameter.Name()) &&
		declared.Initializer == nil &&
		declared.QuestionToken == nil &&
		declared.DotDotDotToken == nil
}
