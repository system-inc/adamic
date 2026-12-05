package ir

import "math"

// ArrayFrom is Array.from({ length: Length }, Callback): a new array of Length elements (ToLength,
// and more than 2^32 - 1 throws Node's RangeError, ir/array_length.go), each the callback's result called with
// undefined and its index, in order. First is the type of the callback's first parameter, which
// undefined is passed as (0 when it has none).
type ArrayFrom struct {
	GraphTypes       []int
	ProgramRegion    bool
	CallbackType     int
	Length, Callback Expression
	Element, First   Type
}

func (ArrayFrom) Type() Type { return Array }

// MayThrow reports whether Array.from({ length }) can be given a length past 2^32 - 1: unless it's a
// constant integer up to it.
func (call ArrayFrom) MayThrow() bool {
	return !ConstantWithin(call.Length, math.Inf(-1), 4294967295)
}

func (ArrayFrom) node() {}
