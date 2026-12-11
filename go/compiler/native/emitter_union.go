package native

import (
	"fmt"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// converted is value, of type from, as a value of type to: a number or a boolean made a Maybe pair
// or put in a union's box, a reference made a union. fresh says it's a new reference the caller now
// owns (a boxed number); otherwise it's borrowed as value was.
func converted(from ir.Type, to ir.Type, value string) (string, bool) {
	switch {
	case from == to:
		return value, false
	case to.IsMaybe() && from == to.Present():
		return maybe(to, value), false
	case to == ir.Weak:
		return fmt.Sprintf("adamic_weak_of(%s)", value), true
	case from == ir.Union && (to == ir.String || to == ir.Object):
		// Coalescing tests the stored nullish tags before this cast.
		return fmt.Sprintf("((%s)(%s))", cType(to), value), false
	case to != ir.Union:
		// Invariant: callers convert only between types lowering lets one stand for the other, a type and its
		// maybe, a reference and a weak, a value and a union, which the cases around this one cover. A cast
		// between any other two representations would read one's bits as the other's.
		panic(fmt.Sprintf("native: no conversion from %d to %d", from, to))
	case from == ir.Number:
		return fmt.Sprintf("adamic_box_number(%s)", value), true
	case from == ir.Boolean:
		return fmt.Sprintf("((%s) ? &adamic_box_true.heap : &adamic_box_false.heap)", value), false
	case from == ir.MaybeNumber:
		return fmt.Sprintf("((%s).present ? adamic_box_number((%s).number) : NULL)", value, value), true
	case from == ir.MaybeBoolean:
		return fmt.Sprintf(
			"(!(%s).present ? NULL : (%s).boolean ? &adamic_box_true.heap : &adamic_box_false.heap)",
			value,
			value,
		), false
	}
	return fmt.Sprintf("((adamic_heap *)(%s))", value), false
}

// box emits a value where a union goes.
func (nativeEmitter *emitter) box(value ir.Expression) string {
	if _, null := value.(ir.Null); null {
		return "&adamic_null"
	}
	boxed, fresh := converted(value.Type(), ir.Union, nativeEmitter.value(value))
	if fresh {
		return nativeEmitter.own(ir.Union, boxed)
	}
	return boxed
}

// narrow emits a union the checker proved to be one member, as that member. A number or a boolean is
// read out of its box now, as JavaScript reads the variable; a reference is the union's, borrowed.
// A checked arm stops unless the heap is that member's class. A fixed object and a dictionary share
// the object kind, so their shape tells them apart: a fixed object is one that isn't a record.
func (nativeEmitter *emitter) narrow(narrow ir.Narrow) string {
	value := nativeEmitter.value(narrow.Value)
	if narrow.Checked {
		kinds := map[ir.Type]string{
			ir.Number:  "number",
			ir.Boolean: "boolean",
			ir.String:  "string",
			ir.Object:  "object",
			ir.Record:  "object",
			ir.Array:   "array",
			ir.Map:     "map",
			ir.Closure: "closure",
		}
		kind, supported := kinds[narrow.To.Present()]
		if !supported {
			// Invariant: lowering checks a narrow only to a type whose heap kind this map names; a type
			// with no entry has no kind tag for the runtime to test.
			panic("compiler bug: unsupported placeholder present arm")
		}
		shape := ""
		switch narrow.To.Present() {
		case ir.Object:
			shape = fmt.Sprintf(" || adamic_record_is((const adamic_object *)%s)", value)
		case ir.Record:
			shape = fmt.Sprintf(" || !adamic_record_is((const adamic_object *)%s)", value)
		}
		if narrow.ReferencesMessage != "" {
			nativeEmitter.line("if (%s == NULL || %s->kind != adamic_kind_array) {", value, value)
			nativeEmitter.indent++
		}
		nativeEmitter.line(
			"if (%s == NULL || %s == &adamic_null || %s->kind != adamic_kind_%s%s) adamic_panic(%s, %d);",
			value,
			value,
			value,
			kind,
			shape,
			cString(narrow.Message),
			len(narrow.Message),
		)
		// A record's shape names its value kind (record.c), and only a record of references holds values a
		// Union reads as they are: a record of numbers or booleans keeps them unboxed, and reading one as a
		// Union would take its bits for a pointer.
		if narrow.ReferencesMessage != "" {
			if narrow.To.Present() != ir.Record {
				// Invariant: lowering sets ReferencesMessage only on cast_dictionary_view.go's checked narrow to a
				// Record.
				panic("compiler bug: a references test on a narrow to other than a record")
			}
			nativeEmitter.line(
				"if (adamic_record_values((const adamic_record *)%s) != adamic_field_reference) adamic_panic(%s, %d);",
				value,
				cString(narrow.ReferencesMessage),
				len(narrow.ReferencesMessage),
			)
			nativeEmitter.indent--
			nativeEmitter.line("}")
		}
	} else if narrow.ReferencesMessage != "" {
		// Invariant: lowering sets ReferencesMessage only on cast_dictionary_view.go's checked narrow to a Record.
		panic("compiler bug: a references test on an unchecked narrow")
	}
	switch narrow.To {
	case ir.Number:
		return nativeEmitter.snapshot(ir.Number, fmt.Sprintf("((const adamic_number_box *)%s)->number", value))
	case ir.Boolean:
		return nativeEmitter.snapshot(ir.Boolean, fmt.Sprintf("((const adamic_boolean_box *)%s)->boolean", value))
	case ir.MaybeNumber:
		return nativeEmitter.snapshot(ir.MaybeNumber, fmt.Sprintf(
			"%s == NULL ? %s : %s",
			value,
			zero(ir.MaybeNumber),
			maybe(ir.MaybeNumber, fmt.Sprintf("((const adamic_number_box *)%s)->number", value)),
		))
	case ir.MaybeBoolean:
		return nativeEmitter.snapshot(ir.MaybeBoolean, fmt.Sprintf(
			"%s == NULL ? %s : %s",
			value,
			zero(ir.MaybeBoolean),
			maybe(ir.MaybeBoolean, fmt.Sprintf("((const adamic_boolean_box *)%s)->boolean", value)),
		))
	}
	return fmt.Sprintf("((%s)%s)", cType(narrow.To), value)
}

// typeOf is the single native emission path for typeof, including comparisons and switches.
// Scalars have no heap header; dynamic references use the runtime's one classifier.
func (nativeEmitter *emitter) typeOf(observation ir.TypeOf) string {
	value := observation.Value
	operand, null := nativeEmitter.typeOfReference(observation)
	named := func(name string) string { return "&adamic_typeof_" + name }
	if _, intrinsic := value.(ir.LibraryGlobal); intrinsic {
		// Built-in identities are opaque headers, so JSON has no class metadata to inspect.
		if value.Type() == ir.Object {
			return named("object")
		}
		return named("function")
	}
	switch value.Type() {
	case ir.Number:
		return named("number")
	case ir.Boolean:
		return named("boolean")
	case ir.MaybeNumber, ir.MaybeBoolean:
		return fmt.Sprintf(
			"((%s).present ? %s : %s)",
			operand,
			named(typeName(value.Type().Present())),
			named("undefined"),
		)
	}
	return fmt.Sprintf("adamic_union_typeof((const adamic_heap *)(%s), %s)", operand, null)
}

// typeName is the name typeof gives a number or a boolean.
func typeName(valueType ir.Type) string {
	if valueType == ir.Boolean {
		return "boolean"
	}
	return "number"
}
