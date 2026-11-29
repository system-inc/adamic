package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
)

// Under rulings.md row 150 (Nov 29), a false answer can pass the argument on whole
// when every incoming member has the fields visible on the remainder and both
// types hold a bare object reference. A union remainder must have an open
// member. Its member-only fields require a separate narrowing before a read.
func (l *lowering) checkedPredicateFalseWhole(call *ast.CallExpression, index int) bool {
	argument := ast.SkipParentheses(call.Arguments.Nodes[index])
	if !predicateReadPosition(argument) || argument.Flags&ast.NodeFlagsOptionalChain != 0 {
		return false
	}
	source := l.checker.GetTypeAtLocation(argument)
	remainder := l.concrete(l.checkedPredicateFalseType(call, argument, source))
	if !l.checkedPredicateWholeRemainder(l.concrete(source), remainder, l.representation) {
		return false
	}
	function := ast.GetContainingFunction(call.AsNode())
	if l.predicateFalseReadMatching(call, argument, func(read *ast.Node) bool {
		return !predicateWholeRead(read, function)
	}) {
		return false
	}
	// At a merge the graph walk defers to the checker's with-and-without
	// narrowing test, so its false observations must also pass the classifier.
	whole := true
	l.predicateUseDirectionsWithReads(call, func(read *ast.Node) {
		whole = whole && predicateWholeRead(read, function)
	})
	return whole
}

func (l *lowering) checkedPredicateWholeRemainder(source, remainder *checker.Type, representation func(*checker.Type) (ir.Type, bool)) bool {
	sourceOf, sourceKnown := representation(source)
	remainderOf, remainderKnown := representation(remainder)
	if !sourceKnown || !remainderKnown || sourceOf != ir.Object || remainderOf != ir.Object {
		return false
	}
	open := false
	for _, member := range flattenedMembers(remainder) {
		of, known := representation(member)
		if !known || of != ir.Object || len(l.checker.GetIndexInfosOfType(member)) != 0 {
			return false
		}
		kind := l.checker.GetTypeOfPropertyOfType(member, "kind")
		open = open || kind != nil && l.tagHoldsAnyNumber(kind)
	}
	if !open || len(l.checker.GetIndexInfosOfType(remainder)) != 0 {
		return false
	}
	members := []*checker.Type{source}
	if source.Flags()&checker.TypeFlagsUnion != 0 {
		members = source.Types()
	}
	for _, property := range l.checker.GetPropertiesOfType(remainder) {
		wanted := l.checker.GetTypeOfSymbol(property)
		if phantomField(wanted) {
			continue
		}
		for _, member := range members {
			held := l.checker.GetTypeOfPropertyOfType(member, property.Name)
			if held == nil {
				return false
			}
			if l.checker.IsReadonlySymbol(property) {
				if !l.checker.IsTypeAssignableTo(held, wanted) {
					return false
				}
				from, fromKnown := l.representation(held)
				to, toKnown := l.representation(wanted)
				if !fromKnown || !toKnown || from != to {
					return false
				}
			} else if !checker.Checker_isTypeIdenticalTo(l.checker, held, wanted) {
				return false
			}
		}
	}
	return true
}

func predicateWholeRead(read, function *ast.Node) bool {
	if read.FlowNodeData() == nil || ast.GetContainingFunction(read) != function {
		return false
	}
	node, parent := read, read.Parent
	for parent != nil && parent.Kind == ast.KindParenthesizedExpression {
		node, parent = parent, parent.Parent
	}
	if parent == nil {
		return false
	}
	switch parent.Kind {
	case ast.KindCallExpression:
		return parent.Expression() != node
	case ast.KindReturnStatement:
		return parent.Expression() == node
	case ast.KindVariableDeclaration, ast.KindPropertyDeclaration, ast.KindParameter, ast.KindBindingElement:
		return parent.Initializer() == node && !ast.IsBindingPattern(parent.Name())
	case ast.KindArrayLiteralExpression:
		return !ast.IsAssignmentTarget(node)
	case ast.KindBinaryExpression:
		binary := parent.AsBinaryExpression()
		switch binary.OperatorToken.Kind {
		case ast.KindEqualsToken, ast.KindAmpersandAmpersandEqualsToken, ast.KindBarBarEqualsToken, ast.KindQuestionQuestionEqualsToken:
			return binary.Right == node && !ast.IsDestructuringAssignment(parent)
		case ast.KindEqualsEqualsEqualsToken, ast.KindExclamationEqualsEqualsToken:
			return binary.Left == node || binary.Right == node
		}
	}
	return false
}
