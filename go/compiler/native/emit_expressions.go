// Functions and declarations moved unchanged from emit.go.
package native

import "github.com/system-inc/adamic/go/compiler/ir"

// narrowedAwayMessage is the panic of a number or a boolean the checker narrowed undefined out of,
// read where a call since put it back (ir.Unwrap). JavaScript would go on computing with undefined.
const narrowedAwayMessage = "undefined where the checker narrowed it away: a call since the narrowing put it back"

// cBitwise are the runtime's bitwise operators (bitwise.c).
var cBitwise = map[ir.Operator]string{
	ir.BitAnd:             "adamic_bitwise_and",
	ir.BitOr:              "adamic_bitwise_or",
	ir.BitXor:             "adamic_bitwise_xor",
	ir.ShiftLeft:          "adamic_shift_left",
	ir.ShiftRight:         "adamic_shift_right",
	ir.ShiftRightUnsigned: "adamic_shift_right_unsigned",
}

var cOperators = map[ir.Operator]string{
	ir.Add: "+", ir.Subtract: "-", ir.Multiply: "*", ir.Divide: "/",
	ir.Less: "<", ir.LessOrEqual: "<=", ir.Greater: ">", ir.GreaterOrEqual: ">=",
	ir.Equal: "==", ir.NotEqual: "!=",
}

// bindAbsentMessage is what Node throws for value.weigh.bind(value) where value holds no weigh, measured on
// Node 24.19 (#8vptg16, J-0rft329): a TypeError, which checkDefinedWhen throws for the prefix.
const bindAbsentMessage = "TypeError: Cannot read properties of undefined (reading 'bind')"
