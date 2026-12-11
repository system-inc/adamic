// Functions and declarations moved unchanged from emit.go.
package native

import (
	"fmt"
	"github.com/system-inc/adamic/go/compiler/ir"
	"strings"
)

// appendsTo is the parts after the first of an assignment text = text + ..., to a string local only
// this function can see: not a global, which a call among the parts could write, not captured, which a
// closure among them could, and not borrowed. Those are the assignments appendTo writes, where text's
// own reference goes to adamic_string_append, which may write in place.
func (nativeEmitter *emitter) appendsTo(statement ir.Assign) ([]ir.Expression, bool) {
	if _, suspended := nativeEmitter.asyncSlots[statement.Local]; suspended {
		return nil, false
	}
	declared := nativeEmitter.program.Locals[statement.Local]
	if declared.Type != ir.String || declared.Global || declared.Captured || declared.Borrowed || statement.Checked {
		return nil, false
	}
	concat, isConcat := statement.Value.(ir.Concat)
	if !isConcat || len(concat.Parts) < 2 {
		return nil, false
	}
	if read, isRead := concat.Parts[0].(ir.Read); !isRead ||
		read.Local != statement.Local ||
		read.Checked ||
		read.Readiness != "" {
		return nil, false
	}
	return concat.Parts[1:], true
}

// appendTo is text = text + parts: the parts first, as JavaScript reads them after text, which only
// this function writes, then the append, which takes text's reference and gives one back.
func (nativeEmitter *emitter) appendTo(local int, parts []ir.Expression) {
	values := make([]string, 0, len(parts))
	for _, part := range parts {
		values = append(values, nativeEmitter.value(part))
	}
	name := nativeEmitter.localName(local)
	nativeEmitter.line(
		"%s = adamic_string_append(%s, %d, (adamic_string *const[]){%s});",
		name,
		name,
		len(values),
		strings.Join(values, ", "),
	)
	// Past V8's longest, a RangeError is pending and text holds what it held, as JavaScript leaves a
	// variable an assignment threw in (ir.StringLengthMayThrow: two parts or more always can).
	nativeEmitter.checkThrown()
}

// stringCall is one of a string's methods. One that can lengthen its string (ir.StringCall's MayThrow)
// can make it longer than V8's longest, and normalize can be given a form that isn't one of the four:
// either leaves a RangeError pending and an empty result, tested once the result is owned, and let go
// with the rest.
func (nativeEmitter *emitter) stringCall(call ir.StringCall) string {
	result := nativeEmitter.stringMethod(call)
	if call.MayThrow() {
		nativeEmitter.checkThrown()
	}
	return result
}

func (nativeEmitter *emitter) stringMethod(call ir.StringCall) string {
	value := nativeEmitter.value(call.Value)
	arguments := make([]string, 0, len(call.Arguments))
	for _, argument := range call.Arguments {
		arguments = append(arguments, nativeEmitter.value(argument))
	}
	switch call.Method {
	case "slice":
		start, end, hasEnd := "0.0", "0.0", false
		if len(arguments) > 0 {
			start = arguments[0]
		}
		if len(arguments) > 1 {
			end, hasEnd = arguments[1], true
		}
		return nativeEmitter.own(
			ir.String,
			fmt.Sprintf("adamic_string_slice(%s, %s, %s, %t)", value, start, end, hasEnd),
		)
	case "codePointAt":
		result := nativeEmitter.temporary()
		nativeEmitter.line("adamic_maybe_number %s = adamic_string_code_point_at(%s, %s);", result, value, arguments[0])
		return result
	case "padStart", "padEnd":
		return nativeEmitter.own(ir.String, fmt.Sprintf(
			"adamic_string_pad(%s, %s, %s, %t)",
			value,
			arguments[0],
			arguments[1],
			call.Method == "padStart",
		))
	case "repeat":
		return nativeEmitter.own(ir.String, fmt.Sprintf("adamic_string_repeat(%s, %s)", value, arguments[0]))
	case "split":
		return nativeEmitter.own(ir.Array, fmt.Sprintf("adamic_string_split(%s, %s)", value, arguments[0]))
	case "indexOf":
		if len(arguments) == 2 {
			return nativeEmitter.snapshot(
				ir.Number,
				fmt.Sprintf("adamic_string_index_of_from(%s, %s, %s)", value, arguments[0], arguments[1]),
			)
		}
		return fmt.Sprintf("adamic_string_index_of(%s, %s)", value, arguments[0])
	case "lastIndexOf":
		return nativeEmitter.snapshot(
			ir.Number,
			fmt.Sprintf("adamic_string_last_index_of(%s, %s)", value, arguments[0]),
		)
	case "trimStart", "trimEnd":
		return nativeEmitter.own(ir.String, fmt.Sprintf(
			"adamic_string_trim_sides(%s, %t, %t)",
			value,
			call.Method == "trimStart",
			call.Method == "trimEnd",
		))
	case "at":
		return nativeEmitter.own(ir.String, fmt.Sprintf("adamic_string_at_relative(%s, %s)", value, arguments[0]))
	case "toUpperCase":
		return nativeEmitter.own(ir.String, fmt.Sprintf("adamic_string_to_upper(%s)", value))
	case "toLowerCase":
		return nativeEmitter.own(ir.String, fmt.Sprintf("adamic_string_to_lower(%s)", value))
	case "normalize":
		return nativeEmitter.own(ir.String, fmt.Sprintf("adamic_string_normalize(%s, %s)", value, arguments[0]))
	case "replace", "replaceAll":
		return nativeEmitter.own(ir.String, fmt.Sprintf(
			"adamic_string_replace(%s, %s, %s, %t)",
			value,
			arguments[0],
			arguments[1],
			call.Method == "replaceAll",
		))
	case "includes":
		if len(arguments) == 2 {
			return nativeEmitter.snapshot(
				ir.Boolean,
				fmt.Sprintf("(adamic_string_index_of_from(%s, %s, %s) != -1)", value, arguments[0], arguments[1]),
			)
		}
		return fmt.Sprintf("(adamic_string_index_of(%s, %s) != -1)", value, arguments[0])
	case "startsWith":
		return fmt.Sprintf("adamic_string_starts_with(%s, %s)", value, arguments[0])
	}
	return fmt.Sprintf("adamic_string_ends_with(%s, %s)", value, arguments[0])
}
