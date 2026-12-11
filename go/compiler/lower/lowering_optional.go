package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// optionalStrings are the optional string parameters of the library methods stage 0 lowers, by
// method and position, with what JavaScript uses when the argument is undefined. These are every one
// in lib.es2024 on a method lowered here (checked against the bundled library's declarations:
// padStart and padEnd's padString, normalize's form, and join's separator, which arrayMethod gives
// its default); localeCompare and the
// toLocale methods take others, and aren't lowered.
var optionalStrings = map[string]map[int]string{
	"padStart":  {1: " "},
	"padEnd":    {1: " "},
	"normalize": {0: "NFC"},
}

// orDefault is an argument to an optional string parameter, as JavaScript reads it: undefined is the
// parameter's default. A string that may be undefined is held as a null reference, which the runtime
// would read as a string, so it's given the default here, where undefined is still visible: undefined
// written out becomes the default itself, and a string | undefined becomes value ?? default.
func (lowering *lowering) orDefault(node *ast.Node, value ir.Expression, fallback string) ir.Expression {
	if _, isUndefined := value.(ir.Undefined); isUndefined {
		return ir.StringConstant{Index: lowering.constant(fallback)}
	}
	if value.Type() != ir.String || !lowering.mayBeUndefined(node) {
		return value
	}
	return ir.Coalesce{Value: value, Fallback: ir.StringConstant{Index: lowering.constant(fallback)}, Of: ir.String}
}

// mayBeUndefined reports whether the checker's type for a node includes undefined, read as the instance
// being lowered makes it: a value typed T, given string | undefined, may be undefined (#sq84qqh).
func (lowering *lowering) mayBeUndefined(node *ast.Node) bool {
	proven := lowering.concrete(lowering.checker.GetTypeAtLocation(node))
	if proven.Flags()&checker.TypeFlagsUndefined != 0 {
		return true
	}
	return proven.Flags()&checker.TypeFlagsUnion != 0 && lowering.includesUndefined(proven)
}
