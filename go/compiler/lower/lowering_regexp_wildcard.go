package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// wildcardRegExpProducers are tsc's two wildcard producers, each pinned by its file and its text's digest.
var wildcardRegExpProducers = map[string]struct{ file, digest string }{
	"getRegexFromPattern": {"utilities.ts", "105331b7ee226acb2a986888ba27efdb8e95e186d424d20a023d53afe0360d2a"},
	"getWildcardDirectories": {
		"commandLineParser.ts",
		"6970f3f2fd00cb6f42efab150a3c5450e8f259c95b4b82e4be955be9ad33baa7",
	},
}

// wildcardRegExpSite is whether node is a new RegExp whose nearest function is one of the pinned producers.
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
		if owner.Kind != ast.KindFunctionDeclaration || owner.Parent == nil ||
			owner.Parent.Kind != ast.KindSourceFile || owner.Name() == nil {
			return false
		}
		pin, ok := wildcardRegExpProducers[owner.Name().Text()]
		return ok && matchesTscImplementation(owner, pin.file, pin.digest)
	}
	return false
}

func (lowering *lowering) wildcardRegExp(arguments []*ast.Node) (ir.Expression, error) {
	if len(arguments) != 2 || !lowering.wildcardRegExpFlags(arguments[1]) {
		return nil, lowering.notYet(arguments[0], "RegExp with a nonconstant pattern")
	}
	values := make([]ir.Expression, len(arguments))
	for index, argument := range arguments {
		value, expressionError := lowering.expression(argument)
		if expressionError != nil {
			return nil, expressionError
		}
		if value.Type() != ir.String {
			return nil, lowering.notYet(argument, "RegExp with a non-string wildcard argument")
		}
		values[index] = value
	}
	return ir.RegExpNew{Wildcard: true, Arguments: values}, nil
}

func (lowering *lowering) wildcardRegExpFlags(node *ast.Node) bool {
	bare := ast.SkipParentheses(node)
	if flags, ok := lowering.constantPattern(bare, 0); ok {
		return flags == "" || flags == "i"
	}
	if bare.Kind != ast.KindConditionalExpression {
		return false
	}
	choice := bare.AsConditionalExpression()
	yes, yesConstant := lowering.constantPattern(choice.WhenTrue, 0)
	no, noConstant := lowering.constantPattern(choice.WhenFalse, 0)
	return yesConstant && noConstant && (yes == "" || yes == "i") && (no == "" || no == "i")
}
