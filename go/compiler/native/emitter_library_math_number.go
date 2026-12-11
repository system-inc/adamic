package native

import (
	"fmt"
	"strings"

	"github.com/system-inc/adamic/go/compiler/ir"
)

func (nativeEmitter *emitter) libraryMathCall(call ir.MathCall) (string, bool) {
	switch call.Function {
	case "clz32", "fround", "imul":
	default:
		return "", false
	}
	arguments := make([]string, len(call.Arguments))
	for index, argument := range call.Arguments {
		arguments[index] = nativeEmitter.snapshot(ir.Number, nativeEmitter.value(argument))
	}
	return nativeEmitter.snapshot(ir.Number, "adamic_math_"+call.Function+"("+strings.Join(arguments, ", ")+")"), true
}

func (nativeEmitter *emitter) libraryNumberCall(call ir.NumberCall) (string, bool) {
	if call.Function == "toBoolean" {
		return nativeEmitter.censusToBoolean(call.Arguments[0]), true
	}
	if call.Function == "hasOwnProperty" || call.Function == "prototypeHasOwnProperty" {
		prototype := "false"
		if call.Function == "prototypeHasOwnProperty" {
			prototype = "true"
		}
		return nativeEmitter.snapshot(
			ir.Boolean,
			"adamic_number_has_own_property("+nativeEmitter.value(call.Arguments[0])+", "+prototype+")",
		), true
	}
	if call.Function != "convert" {
		return "", false
	}
	argument := call.Arguments[0]
	value := nativeEmitter.value(argument)
	switch argument.Type() {
	case ir.Boolean:
		value = "(double)(" + value + ")"
	case ir.String:
		value = "adamic_number_from_string(" + value + ")"
	case ir.Union:
		value = "adamic_number_from_union(" + value + ")"
	case ir.MaybeNumber, ir.MaybeBoolean:
		value = nativeEmitter.snapshot(argument.Type(), value)
		field := "number"
		if argument.Type() == ir.MaybeBoolean {
			field = "boolean"
		}
		value = fmt.Sprintf("(%s.present ? (double)%s.%s : NAN)", value, value, field)
	}
	return nativeEmitter.snapshot(ir.Number, value), true
}
