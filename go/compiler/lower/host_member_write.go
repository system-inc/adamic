package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// hostMemberWrite is a write recv.m = value whose m a program declares as a method of an interface or a
// type literal, which lowering let through where main stops it (hostMemberWritable) and checkHostMemberWrites
// judges once lowering is done: target is the write, value what it writes, site its store's
// ir.SetProperty.Site, the mark that finds the store again after assignAllocationSites renumbers every
// body, or 0 while lowering hasn't stored it, and stop the error main gives for the write, unchanged:
// methodValueRefusal's refusal of a method read as a value where that rule refuses it, or setProperty's
// stop at replacing a represented method where it doesn't. The deferral may only admit, so every road
// that doesn't end in a store checkHostMemberWrites admits ends in stop, but for a value that doesn't fit
// a type the literal is held as, whose stop is checkHostMemberWrites' own (hostMemberHolder).
type hostMemberWrite struct {
	target *ast.Node
	value  *ast.Node
	site   int
	stop   error
}

// hostMemberAssignment is the plain `=` statement whose whole left side target is, through any
// parentheses, when target is a property access by a name, never ?., and nil otherwise.
func hostMemberAssignment(target *ast.Node) *ast.Node {
	if target.Kind != ast.KindPropertyAccessExpression ||
		target.AsPropertyAccessExpression().QuestionDotToken != nil ||
		!ast.IsIdentifier(target.Name()) {
		return nil
	}
	held := target
	for held.Parent != nil && held.Parent.Kind == ast.KindParenthesizedExpression {
		held = held.Parent
	}
	assignment := held.Parent
	if assignment == nil ||
		assignment.Kind != ast.KindBinaryExpression ||
		assignment.AsBinaryExpression().OperatorToken.Kind != ast.KindEqualsToken ||
		assignment.AsBinaryExpression().Left != held {
		return nil
	}
	if assignment.Parent == nil || assignment.Parent.Kind != ast.KindExpressionStatement {
		return nil
	}
	return assignment
}

// hostMemberField is the value literal holds as its own field name, set and present, or nil where it holds
// none.
func hostMemberField(literal ir.ObjectLiteral, name string) ir.Expression {
	var held ir.Expression
	for _, field := range literal.Fields {
		if field.Name == name && !field.Absent && !field.Uninitialized {
			held = field.Value
		}
	}
	return held
}
