package native

import (
	"fmt"
	"github.com/system-inc/adamic/go/compiler/ir"
	"strings"
)

// The runtime returns a borrowed slot snapshot only after validating its physical storage.
// Lowering must supply a complete runtime contract before using this for an admitted cast.
type checkedViewReadHook func(*emitter, ir.Property, string) (string, bool)

var checkedViewReadAdapter checkedViewReadHook

func (nativeEmitter *emitter) viewField(property ir.Property) string {
	return nativeEmitter.viewFieldAt(property, "")
}

// viewFieldAt is viewField from object, the receiver already evaluated, or from property.Object when
// object is empty.
func (nativeEmitter *emitter) viewFieldAt(property ir.Property, object string) string {
	if checkedViewReadAdapter != nil {
		if value, handled := checkedViewReadAdapter(nativeEmitter, property, object); handled {
			return value
		}
	}
	if property.Unset {
		return nativeEmitter.placeholderViewField(property, object)
	}
	receiver := object
	if receiver == "" {
		receiver = nativeEmitter.value(property.Object)
	}
	value := nativeEmitter.viewFieldObject(property, receiver)
	nativeEmitter.staticViewRead(property, value)
	return value
}

// viewFieldObject reads property's checked field from object, the receiver already evaluated.
func (nativeEmitter *emitter) viewFieldObject(property ir.Property, object string) string {
	slot := nativeEmitter.temporary()
	names := map[ir.Type]string{
		ir.Number:  "number",
		ir.Boolean: "boolean",
		ir.String:  "string",
		ir.Object:  "object",
		ir.Array:   "array",
		ir.Map:     "Map",
	}
	name, supported := names[property.Of]
	if !supported || property.Absent || property.Method {
		// Invariant: lowering admits a checked field read only with a complete contract (the hook's
		// comment above): a present field, not a method, of one of the kinds the runtime's view names.
		panic("compiler bug: incomplete checked field contract")
	}
	if property.ViewType != "" {
		name = property.ViewType
	}
	read := fmt.Sprintf(
		"adamic_object_view(%s, %s, &%s, %d, %s, %s)",
		object,
		cString(property.Name),
		nativeEmitter.cache(),
		property.Of,
		cString(name),
		cString(property.View),
	)
	absent := ""
	if property.Optional {
		// ?. reads undefined from an absent receiver before any slot is looked at. A present one is
		// checked as any other read is.
		receiver := nativeEmitter.temporary()
		nativeEmitter.line("%s %s = %s;", cType(property.Object.Type()), receiver, object)
		absent = receiver + " == NULL"
		read = fmt.Sprintf(
			"%s ? (adamic_value){0} : adamic_object_view(%s, %s, &%s, %d, %s, %s)",
			absent,
			receiver,
			cString(property.Name),
			nativeEmitter.cache(),
			property.Of,
			cString(name),
			cString(property.View),
		)
	}
	nativeEmitter.line("adamic_value %s = %s;", slot, read)
	value := unslotted(property.Of, fmt.Sprintf("%s.%s", slot, member(property.Of)))
	if len(property.ViewAllowed) != 0 {
		tests := nativeEmitter.viewLiteralTests(property.Of, value, property.ViewAllowed)
		if absent != "" {
			nativeEmitter.line(
				"if (!(%s) && !(%s)) adamic_view_literal_failure(%s, %s, %d, %s);",
				absent,
				strings.Join(tests, " || "),
				cString(property.View),
				cString(name),
				property.Of,
				slot,
			)
		} else {
			nativeEmitter.line(
				"if (!(%s)) adamic_view_literal_failure(%s, %s, %d, %s);",
				strings.Join(tests, " || "),
				cString(property.View),
				cString(name),
				property.Of,
				slot,
			)
		}
	}
	if property.Of.IsReference() {
		return nativeEmitter.own(property.Of, fmt.Sprintf("adamic_retain((%s)%s)", cType(property.Of), value))
	}
	if property.Optional {
		// Through ?., a number or a boolean is the maybe pair an absent receiver leaves empty.
		return nativeEmitter.snapshot(
			property.Type(),
			fmt.Sprintf("(%s ? %s : %s)", absent, zero(property.Type()), maybe(property.Type(), value)),
		)
	}
	return nativeEmitter.snapshot(property.Of, value)
}
