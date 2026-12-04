package ir

import "math"

// A number format given an argument out of its range throws Node's RangeError, which a catch takes
// (runtime/number.c, dtoa.c and radix.c set it on the pending word). Lowering counts the calls that
// can, the flow graph gives them an exception edge, and the emitter tests the word after each one.

// formatArguments are the arguments each number format takes without throwing.
var formatArguments = map[string][2]float64{"toExponential": {0, 100}, "toPrecision": {1, 100}, "toString": {2, 36}}

// MayThrow reports whether the argument can be out of the method's range. Left out, it can't: each
// method has a meaning of its own for that (NumberFormat).
func (call NumberFormat) MayThrow() bool {
	bounds := formatArguments[call.Method]
	return call.Argument != nil && !ConstantWithin(call.Argument, bounds[0], bounds[1])
}

// ConstantWithin reports whether a value is a constant integer from low to high, which a call taking
// it can't fail on.
func ConstantWithin(value Expression, low float64, high float64) bool {
	constant, isConstant := value.(NumberConstant)
	return isConstant &&
		constant.Value >= low &&
		constant.Value <= high &&
		(high == math.MaxFloat64 || constant.Value == math.Trunc(constant.Value)) &&
		!math.IsInf(constant.Value, 0)
}

// NumberFormat is Value.toExponential(Argument), Value.toPrecision(Argument) or
// Value.toString(Argument), the radix, as Method says. Argument is nil when the call has none,
// which means something of its own to each (the shortest digits, String(Value), and radix 10).
type NumberFormat struct {
	Method   string
	Value    Expression
	Argument Expression
}

func (NumberFormat) Type() Type { return String }

func (NumberFormat) node() {}
