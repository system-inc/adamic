package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// keepingNesting is what a keeping walk carries across its modes. from and to bound growth: a generic
// that instantiates itself deeper is a new type at every level. open bounds repetition: an ordinary
// union block starts a fresh visited, so a lap that comes back to the same storage pair through a
// callable slot (a field or member whose parameter holds its own union) is seen only here (#ttq1599).
type keepingNesting struct {
	from, to typeNesting
	open     map[keepingPair]bool
}

// keepingPair is one storage comparison open on the walk's path.
type keepingPair struct {
	from, to       *checker.Type
	singleCallable bool
}

// restAdapters is the closed list of intrinsic adapters a rest function literal may be handed to with
// its rest hidden by the callback's type (Adamic's ruling on #2t3h708, Language's premise): each takes
// the literal at a callback parameter the library itself calls, calls it by the function's own
// signature, packing a rest's tail and freeing it at the call's end, and neither returns nor stores it.
// A name joins only with its own witness of that shape, agreeing with Node natively under the sanitizers
// and the leak check, and on the JavaScript backend. Any callback not on the list is judged by
// restHiddenWithin, so it stays NotYet.
var restAdapters = map[string]string{
	"sort": "an array's sort comparator, closureComparator's adapter, witnessed by comparator_rest/rest_sort.a (#kwns2n5)",
}

// restHiddenPair is a pair restHiddenWithin has judged, at its polarity.
type restHiddenPair struct {
	from, to *checker.Type
	flipped  bool
}

// libraryDeclaredMethod reports whether a property is a method every declaration of which is in TypeScript's
// bundled library.
func libraryDeclaredMethod(property *ast.Symbol) bool {
	if property.Flags()&ast.SymbolFlagsMethod == 0 || len(property.Declarations()) == 0 {
		return false
	}
	for _, declaration := range property.Declarations() {
		if !load.IsLibrary(ast.GetSourceFileOfNode(declaration)) {
			return false
		}
	}
	return true
}

// fit makes a value fit where a value of type to goes: a number or a boolean, or undefined, where
// number | undefined or boolean | undefined goes, since that is two words and they are one. It also
// unwraps a maybe value the checker narrowed to its present type. Anything else is left as it is.
func fit(value ir.Expression, to ir.Type) ir.Expression {
	if discarded, ok := value.(ir.Void); ok && (to.IsMaybe() || to.IsReference()) {
		discarded.Of = to
		return discarded
	}
	if to == ir.Weak && value != nil && value.Type() != ir.Weak {
		return ir.WeakOf{Value: value}
	}
	if to == ir.Union && value != nil && value.Type() != ir.Union {
		return ir.Box{Value: value}
	}
	if _, isNull := value.(ir.Null); isNull && to.IsReference() && to != ir.Union {
		return ir.Null{Of: to}
	}
	if _, isUndefined := value.(ir.Undefined); isUndefined && to.IsReference() && to != ir.Union {
		// undefined going where a string, an array or a function may be missing is that reference,
		// missing: typed as it, so the C holding it is.
		return ir.Undefined{Of: to}
	}
	if !to.IsMaybe() || value == nil {
		if value != nil && value.Type().IsMaybe() && value.Type().Present() == to {
			return ir.Unwrap{Value: value}
		}
		return value
	}
	if value.Type() == to.Present() {
		return ir.MaybeOf{Value: value, Of: to}
	}
	if _, isUndefined := value.(ir.Undefined); isUndefined {
		return ir.MaybeOf{Of: to}
	}
	return value
}

var arithmetic = map[ast.Kind]ir.Operator{
	ast.KindPlusToken:             ir.Add,
	ast.KindMinusToken:            ir.Subtract,
	ast.KindAsteriskToken:         ir.Multiply,
	ast.KindSlashToken:            ir.Divide,
	ast.KindPercentToken:          ir.Remainder,
	ast.KindAsteriskAsteriskToken: ir.Power,
}

// bitwise are the binary bitwise operators, on two numbers.
var bitwise = map[ast.Kind]ir.Operator{
	ast.KindAmpersandToken:                         ir.BitAnd,
	ast.KindBarToken:                               ir.BitOr,
	ast.KindCaretToken:                             ir.BitXor,
	ast.KindLessThanLessThanToken:                  ir.ShiftLeft,
	ast.KindGreaterThanGreaterThanToken:            ir.ShiftRight,
	ast.KindGreaterThanGreaterThanGreaterThanToken: ir.ShiftRightUnsigned,
}

var comparisons = map[ast.Kind]ir.Operator{
	ast.KindLessThanToken:          ir.Less,
	ast.KindLessThanEqualsToken:    ir.LessOrEqual,
	ast.KindGreaterThanToken:       ir.Greater,
	ast.KindGreaterThanEqualsToken: ir.GreaterOrEqual,
}

func typeName(valueType ir.Type) string {
	if valueType.IsTypedArray() {
		return typedArrayName(valueType)
	}
	switch valueType {
	case ir.Number:
		return "number"
	case ir.Boolean:
		return "boolean"
	case ir.String:
		return "string"
	case ir.MaybeNumber:
		return "number | undefined"
	case ir.MaybeBoolean:
		return "boolean | undefined"
	case ir.Union:
		return "union of differently held members"
	}
	return "value"
}

// slotless reports whether a value of the type can't yet be held in one word: a field, an element, a
// map's value, a cell, or a function value's argument or result. number | undefined is packed into
// one (a reserved NaN is undefined); boolean | undefined has a tagged byte for object fields
// (censusFieldSlotless) and for a captured local's cell (#fds729j), but remains unsupported in the
// other slot contexts, and a Union has to be boxed on its way in, which stage 0 does only where a
// variable, a parameter, a result or a cell takes one.
func slotless(valueType ir.Type) bool {
	return valueType == ir.MaybeBoolean || valueType == ir.Union
}

// A fitted Union occupies one counted reference. Keep the general slot refusal
// for callers that have not arranged boxing, and optional booleans for Map slots.
func boxedSlot(valueType ir.Type) bool {
	return !slotless(valueType) || valueType == ir.Union
}
