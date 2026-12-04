package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

func inspectorDeclaredUndefined(of *checker.Type) bool {
	if of.Flags()&checker.TypeFlagsUndefined != 0 {
		return true
	}
	if of.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range of.Types() {
			if inspectorDeclaredUndefined(member) {
				return true
			}
		}
	}
	return false
}

// Exactly undefined and string literal types are outside this inspector arm.
// Unions count only when every member is one of those types. Null, void, never,
// broad string, any, unknown and all object types are deliberately unclassified.
func inspectorOutsideArm(of *checker.Type) bool {
	if of.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range of.Types() {
			if !inspectorOutsideArm(member) {
				return false
			}
		}
		return len(of.Types()) != 0
	}
	return of.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsStringLiteral) != 0
}

func inspectorReceiverRoot(node *ast.Node) *ast.Node {
	for receiver := node; receiver != nil; {
		receiver = ast.SkipOuterExpressions(receiver, ast.OEKAll)
		switch receiver.Kind {
		case ast.KindPropertyAccessExpression, ast.KindElementAccessExpression, ast.KindCallExpression,
			ast.KindNewExpression:
			receiver = receiver.Expression()
		default:
			if ast.IsIdentifier(receiver) {
				return receiver
			}
			return nil
		}
	}
	return nil
}

// A refusal can name a property access or its name. Both identify the same
// member operation. Calls/new stay themselves; the trap cover walk visits the
// callee property beneath them, so every recorded key is an exact AST descendant.
func inspectorContractNode(node *ast.Node) *ast.Node {
	if node != nil &&
		node.Parent != nil &&
		node.Parent.Kind == ast.KindPropertyAccessExpression &&
		node.Parent.Name() == node {
		return node.Parent
	}
	return node
}
