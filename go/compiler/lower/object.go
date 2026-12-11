package lower

import (
	"math"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// numberConstants are Number's constants, and the globals NaN and Infinity.
var numberConstants = map[string]float64{
	"MAX_SAFE_INTEGER": 9007199254740991, "MIN_SAFE_INTEGER": -9007199254740991,
	"EPSILON": 2.220446049250313e-16, "MAX_VALUE": math.MaxFloat64, "MIN_VALUE": math.SmallestNonzeroFloat64,
	"POSITIVE_INFINITY": math.Inf(1), "NEGATIVE_INFINITY": math.Inf(-1), "NaN": math.NaN(), "Infinity": math.Inf(1),
}

// mathFunctions are the Math functions 0.1 has (documentation/0.1.md), with how many arguments each takes;
// -1 is any number.
var mathFunctions = map[string]int{
	"abs": 1, "ceil": 1, "floor": 1, "round": 1, "trunc": 1, "sign": 1, "sqrt": 1,
	"pow": 2, "max": -1, "min": -1,
	// V8's fdlibm, ported bit for bit (runtime/ieee754.c), and its hypot (runtime/hypot.c).
	"sin": 1, "cos": 1, "tan": 1, "asin": 1, "acos": 1, "atan": 1, "atan2": 2,
	"sinh": 1, "cosh": 1, "tanh": 1, "asinh": 1, "acosh": 1, "atanh": 1,
	"exp": 1, "expm1": 1, "log": 1, "log1p": 1, "log2": 1, "log10": 1, "cbrt": 1, "hypot": -1,
}

// refusedRandom stops Math.random until it's built: from the OS's entropy, with V8's range, under the
// oracle discipline the current time follows (a fixture prints facts about it, never the value). Ruled
// November 1, 2026: determinism is how we test, not what the language is, so this is not yet, not a
// refusal (documentation/0.1.md).
func refusedRandom(lowering *lowering, node *ast.Node) error {
	return lowering.notYet(node, "Math.random")
}

// arrayMethods are the array methods arrayMethod lowers, beside the visits.
var arrayMethods = map[string]bool{
	"push": true, "join": true, "slice": true, "sort": true, "map": true, "reduce": true,
	"includes": true, "indexOf": true, "at": true, "reverse": true, "concat": true, "splice": true,
	"fill": true,
}

// visits are the array methods that call a function per element and look at what it returns.
var visits = map[string]struct{}{"forEach": {}, "filter": {}, "some": {}, "every": {}, "find": {}, "findIndex": {}}

// stringMethods are the string methods stringCall lowers: the types of their arguments, and how many
// may be left out, each filled in with JavaScript's default.
var stringMethods = map[string]struct {
	arguments []ir.Type
	optional  int
}{
	"slice":       {[]ir.Type{ir.Number, ir.Number}, 2},
	"codePointAt": {[]ir.Type{ir.Number}, 1},
	"padStart":    {[]ir.Type{ir.Number, ir.String}, 1},
	"padEnd":      {[]ir.Type{ir.Number, ir.String}, 1},
	"repeat":      {[]ir.Type{ir.Number}, 0},
	"indexOf":     {[]ir.Type{ir.String, ir.Number}, 1},
	"includes":    {[]ir.Type{ir.String, ir.Number}, 1},
	"startsWith":  {[]ir.Type{ir.String}, 0},
	"endsWith":    {[]ir.Type{ir.String}, 0},
	"split":       {[]ir.Type{ir.String}, 0},
	"lastIndexOf": {[]ir.Type{ir.String}, 0},
	"trimStart":   {nil, 0},
	"trimEnd":     {nil, 0},
	"toUpperCase": {nil, 0},
	"toLowerCase": {nil, 0},
	"normalize":   {[]ir.Type{ir.String}, 1},
	"at":          {[]ir.Type{ir.Number}, 0},
	// A pattern that's a string, and a replacement that's a string: a regular expression or a
	// function there isn't a string, and stays not yet.
	"replace":    {[]ir.Type{ir.String, ir.String}, 0},
	"replaceAll": {[]ir.Type{ir.String, ir.String}, 0},
}

// numberFunctions are the functions of Number that 0.1 has (documentation/0.1.md), with what each takes; the
// last of parseInt's, the radix, may be left out.
var numberFunctions = map[string][]ir.Type{
	"parseInt": {ir.String, ir.Number}, "parseFloat": {ir.String},
	"isNaN": {ir.Number}, "isFinite": {ir.Number}, "isInteger": {ir.Number}, "isSafeInteger": {ir.Number},
}

// writtenOut reports whether a new Map's argument is its pairs written out: an array literal of
// [key, value] literals, each set in order as written.
func writtenOut(pairs *ast.Node) bool {
	if pairs.Kind != ast.KindArrayLiteralExpression {
		return false
	}
	for _, pair := range pairs.AsArrayLiteralExpression().Elements.Nodes {
		pair = ast.SkipParentheses(pair)
		if pair.Kind != ast.KindArrayLiteralExpression || len(pair.AsArrayLiteralExpression().Elements.Nodes) != 2 {
			return false
		}
		for _, element := range pair.AsArrayLiteralExpression().Elements.Nodes {
			if element.Kind == ast.KindSpreadElement || element.Kind == ast.KindOmittedExpression {
				return false
			}
		}
	}
	return true
}

// hasSpread reports whether a call spreads an argument: Math.max(...values).
func hasSpread(call *ast.Node) bool {
	for _, argument := range call.AsCallExpression().Arguments.Nodes {
		if argument.Kind == ast.KindSpreadElement {
			return true
		}
	}
	return false
}

// isCallee reports whether a property read is the expression a call calls, parentheses aside, or the
// operand of a non-null assertion that is (assertedCallee).
func isCallee(written *ast.Node) bool {
	node := written
	for node.Parent != nil && node.Parent.Kind == ast.KindParenthesizedExpression {
		node = node.Parent
	}
	return node.Parent != nil &&
		node.Parent.Kind == ast.KindCallExpression &&
		node.Parent.AsCallExpression().Expression == node || assertedCallee(node)
}
