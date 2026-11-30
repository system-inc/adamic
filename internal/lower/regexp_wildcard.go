package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/internal/ir"
)

var wildcardRegExpProducers = map[string]struct{ file, digest string }{
	"getRegexFromPattern":    {"utilities.ts", "105331b7ee226acb2a986888ba27efdb8e95e186d424d20a023d53afe0360d2a"},
	"getWildcardDirectories": {"commandLineParser.ts", "6970f3f2fd00cb6f42efab150a3c5450e8f259c95b4b82e4be955be9ad33baa7"},
}

func wildcardRegExpSite(node *ast.Node) bool {
	if node.Kind != ast.KindNewExpression {
		return false
	}
	callee := ast.SkipParentheses(node.AsNewExpression().Expression)
	if callee.Kind != ast.KindIdentifier || callee.Text() != "RegExp" {
		return false
	}
	for owner := node.Parent; owner != nil; owner = owner.Parent {
		if !ast.IsFunctionLikeOrClassStaticBlockDeclaration(owner) {
			continue
		}
		if owner.Kind != ast.KindFunctionDeclaration || owner.Parent == nil || owner.Parent.Kind != ast.KindSourceFile || owner.Name() == nil {
			return false
		}
		pin, ok := wildcardRegExpProducers[owner.Name().Text()]
		return ok && matchesTscImplementation(owner, pin.file, pin.digest)
	}
	return false
}

func (l *lowering) wildcardRegExp(args []*ast.Node) (ir.Expression, error) {
	if len(args) != 2 || !l.wildcardRegExpFlags(args[1]) {
		return nil, l.notYet(args[0], "RegExp with a nonconstant pattern")
	}
	arguments := make([]ir.Expression, len(args))
	for i, arg := range args {
		value, err := l.expression(arg)
		if err != nil {
			return nil, err
		}
		if value.Type() != ir.String {
			return nil, l.notYet(arg, "RegExp with a non-string wildcard argument")
		}
		arguments[i] = value
	}
	return ir.RegExpNew{Wildcard: true, Arguments: arguments}, nil
}

func (l *lowering) wildcardRegExpFlags(node *ast.Node) bool {
	node = ast.SkipParentheses(node)
	if flags, ok := l.constantPattern(node, 0); ok {
		return flags == "" || flags == "i"
	}
	if node.Kind != ast.KindConditionalExpression {
		return false
	}
	choice := node.AsConditionalExpression()
	yes, yesConstant := l.constantPattern(choice.WhenTrue, 0)
	no, noConstant := l.constantPattern(choice.WhenFalse, 0)
	return yesConstant && noConstant && (yes == "" || yes == "i") && (no == "" || no == "i")
}
