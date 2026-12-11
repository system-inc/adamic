package lower

import "github.com/microsoft/TypeScript/tsc/shim/ast"

// refusal is one construct Adamic 0.1 doesn't allow (documentation/0.1.md, "What's refused in 0.1"), and the
// fix to offer for it.
type refusal struct {
	what string
	fix  string
}

// refusals by syntax kind. Each is checked before lowering, so a program learns it has written
// something 0.1 refuses for good, never that stage 0 hasn't got to it yet.
var refusals = map[ast.Kind]refusal{
	ast.KindNonNullExpression: {
		"the non-null assertion !",
		"write ?? panic('why it can't be missing'), or narrow and handle the missing case",
	},
	ast.KindDecorator: {
		"a decorator",
		"write the behavior where it applies; 0.1 doesn't rewrite classes at runtime",
	},
	ast.KindWithStatement:    {"with", "name the object you mean"},
	ast.KindExportAssignment: {"export default", "export by name: one name for one thing"},
}

// refusedOperators are binary operators 0.1 refuses.
var refusedOperators = map[ast.Kind]refusal{
	ast.KindEqualsEqualsToken:      {"==", "use ===, which doesn't coerce"},
	ast.KindExclamationEqualsToken: {"!=", "use !==, which doesn't coerce"},
}

func init() { refusalRules.register(1400, "syntaxRefusal", (*lowering).syntaxRefusal) }

func init() { refusalRules.register(2300, "operatorRefusal", (*lowering).operatorRefusal) }

func init() { refusalRules.register(2400, "asyncGeneratorRefusal", (*lowering).asyncGeneratorRefusal) }

func init() {
	refusalRules.register(2800, "shorthandLibraryMethodGap", (*lowering).shorthandLibraryMethodGap)
}

func init() { refusalRules.register(2900, "methodValueRefusal", (*lowering).methodValueRefusal) }

// called reports whether a property access is what a call calls, through any parentheses around it:
// a method called on its object, which keeps it.
func called(node *ast.Node) bool {
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	return outer.Parent != nil &&
		outer.Parent.Kind == ast.KindCallExpression &&
		outer.Parent.AsCallExpression().Expression == outer
}

// assertedCallee reports whether a property access is the operand of a non-null assertion that is what a
// call calls, through any parentheses: o.m!(), which JavaScript runs as o.m(), so the call keeps its
// object as a method call does, the assertion's check made on what the lookup finds (callClosure's
// ir.Coalesce arm, ir.MethodCallee, #0bxc4jh).
func assertedCallee(node *ast.Node) bool {
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	return outer.Parent != nil && outer.Parent.Kind == ast.KindNonNullExpression && called(outer.Parent)
}

// scannedText is an identifier's name, or this.
func scannedText(node *ast.Node) string {
	if node.Kind == ast.KindThisKeyword {
		return "this"
	}
	return node.Text()
}

// asyncGenerator recognizes each function form independently of the synchronous generator gate.
func asyncGenerator(node *ast.Node) bool {
	if !ast.HasSyntacticModifier(node, ast.ModifierFlagsAsync) {
		return false
	}
	switch node.Kind {
	case ast.KindFunctionDeclaration:
		return node.AsFunctionDeclaration().AsteriskToken != nil
	case ast.KindFunctionExpression:
		return node.AsFunctionExpression().AsteriskToken != nil
	case ast.KindMethodDeclaration:
		return node.AsMethodDeclaration().AsteriskToken != nil
	}
	return false
}
