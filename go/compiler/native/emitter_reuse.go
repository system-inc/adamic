package native

import (
	"fmt"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// variable emits the check for undefined of an expression variableRead took apart, when it has one,
// and is the variable's own name: what reuse takes over or moves is the variable, never a copy of it
// (a global's read retains one).
func (nativeEmitter *emitter) variable(expression ir.Expression, read ir.Read) string {
	name := nativeEmitter.localName(read.Local)
	if read.Readiness != "" {
		nativeEmitter.checkReadyRead(read.Local, read.Readiness)
	}
	if defined, ok := expression.(ir.Defined); ok {
		nativeEmitter.checkDefined(name, defined.Message)
	}
	return name
}

// checkDefined emits the failed read as a catchable TypeError, or an invariant panic.
func (nativeEmitter *emitter) checkDefined(value string, message string) {
	nativeEmitter.checkDefinedWhen(value+" == NULL", message)
}

// checkDefinedWhen is checkDefined where absent, a C condition, says the value isn't there: a narrowed
// method callee is missing when the object's lookup found neither a field's value nor a method
// (callThrough).
func (nativeEmitter *emitter) checkDefinedWhen(absent string, message string) {
	nativeEmitter.line("if (%s) {", absent)
	if (ir.Defined{Message: message}).Throws() {
		nativeEmitter.line(
			"\tstatic adamic_string error_message = ADAMIC_STRING(%s);",
			cString(strings.TrimPrefix(message, "TypeError: ")),
		)
		nativeEmitter.line("\tstatic adamic_string error_name = ADAMIC_STRING(\"TypeError\");")
		nativeEmitter.line("\tadamic_thrown = adamic_error_new(&error_message);")
		nativeEmitter.line("\tadamic_release(adamic_thrown->slots[0].reference);")
		nativeEmitter.line("\tadamic_thrown->slots[0].reference = adamic_retain(&error_name);")
		nativeEmitter.checkThrown()
	} else {
		nativeEmitter.line("\tstatic const char message[] = %s;", cArray(message))
		nativeEmitter.line("\tadamic_panic(message, sizeof message - 1);")
	}
	nativeEmitter.line("}")
}

// reused emits a spread the plan reuses: when its object's count is 1, the object itself, with the
// literal's fields written over its own; otherwise a copy, as any spread. Either way the result is a
// reference the statement owns.
func (nativeEmitter *emitter) reused(literal ir.ObjectLiteral) (string, bool) {
	if literal.ProgramRegion || nativeEmitter.graphTypes(literal.GraphTypes) {
		return "", false
	}
	read, ok := variableRead(literal.Spread)
	if !ok || !nativeEmitter.reuse.spreads[nativeEmitter.at][read.Local] {
		return "", false
	}
	source := nativeEmitter.variable(literal.Spread, read)
	unique := nativeEmitter.temporary()
	// Checked before any field's value is evaluated, which can't make anything else hold it: the plan
	// saw that nothing in this instruction but the literal reads the source, and only its fields.
	held := fmt.Sprintf("(%s && !%s->frozen)", nativeEmitter.graphUnique(source), source)
	if literal.SpreadMaybeUndefined {
		// Undefined is nothing to take over: the object is made as JavaScript's {} is (spreadCopy).
		held = fmt.Sprintf("(%s != NULL && %s)", source, held)
	}
	nativeEmitter.line("bool %s = %s;", unique, held)
	object := nativeEmitter.own(
		ir.Object,
		fmt.Sprintf("(%s ? adamic_retain(%s) : %s)", unique, source, nativeEmitter.spreadCopy(literal, source)),
	)
	nativeEmitter.emptySpread(literal, source, object)
	replaced := map[string]bool{}
	for _, field := range literal.Fields {
		replaced[field.Name] = true
	}
	outer := nativeEmitter.taking
	nativeEmitter.taking = &taking{source: read.Local, unique: unique, replaced: replaced}
	values := make([]string, 0, len(literal.Fields))
	for _, field := range literal.Fields {
		values = append(values, nativeEmitter.value(field.Value))
	}
	nativeEmitter.taking = outer
	for index, field := range literal.Fields {
		slot := nativeEmitter.temporary()
		cache := nativeEmitter.cache()
		nativeEmitter.line(
			"adamic_value *%s = adamic_object_field(%s, %s, &%s);",
			slot,
			object,
			cString(field.Name),
			cache,
		)
		if field.Nullish == 0 && nativeEmitter.fieldTypesNeeded() {
			nativeEmitter.line(
				"adamic_object_field_types(%s)[adamic_slot_index(%s, %s)] = %s;",
				object,
				object,
				slot,
				fieldInitialRepresentation(field, ""),
			)
		}
		if nativeEmitter.program.UninitializedFields[field.Name] {
			nativeEmitter.line(
				"adamic_object_initialized(%s)[adamic_slot_index(%s, %s)] = %d;",
				object,
				object,
				slot,
				map[bool]int{true: 0, false: 1}[field.Uninitialized && !field.Unset],
			)
		}
		if field.Value.Type().IsReference() {
			// A field moved out of a unique object left `NULL` behind, and releasing that is nothing.
			nativeEmitter.line("adamic_release(%s->reference);", slot)
			nativeEmitter.line("%s->reference = %s;", slot, nativeEmitter.kept(values[index]))
		} else {
			nativeEmitter.line(
				"%s->%s = %s;",
				slot,
				member(field.Value.Type()),
				slotted(field.Value.Type(), values[index]),
			)
		}
		if field.Nullish != 0 && nativeEmitter.fieldTypesNeeded() {
			nativeEmitter.line(
				"adamic_object_field_types(%s)[adamic_slot_index(%s, %s)] = %s;",
				object,
				object,
				slot,
				fieldInitialRepresentation(field, slot+"->reference"),
			)
		}
		if nativeEmitter.constructionNeeded() {
			// #sx8pbw1's publish gap, as objectLiteral's spread arm: the object taken over or copied keeps a slot its
			// staged source reserved absent unwritten, so the field written there is published and made ready.
			nativeEmitter.line(
				"adamic_object_publish(%s, adamic_slot_index(%s, %s)); adamic_object_initialized(%s)[adamic_slot_index(%s, %s)] = %d;",
				object,
				object,
				slot,
				object,
				object,
				slot,
				map[bool]int{true: 0, false: 1}[field.Uninitialized && !field.Unset],
			)
		}
	}
	// A spread produces a plain object, even when its source allocation is reused.
	nativeEmitter.line("%s->class = NULL;", object)
	nativeEmitter.line("%s->tuple = false;", object)
	return object, true
}

// spreadCopy is the object a spread that isn't reused starts from: a copy of the source's, or, when
// the source may be undefined and is, a new object with the source type's other fields and the
// literal's own, as JavaScript's { ...undefined } is {} with the literal's fields written in.
//
// A spread copies presence per slot (family 65, Adamic's ruling on #bbssdcy): the copy keeps the slots its
// actual source has as own keys and leaves the rest absent (object.c's adamic_object_copy_checked), never
// reading the source's type. An undefined source has no own keys, so its object is made as construction
// storage with every slot reserved and none present; the literal's own fields are published as they are
// written (objectLiteral, reused), and the type's other fields stay absent, so in, keys and JSON find only
// what { ...undefined } holds on Node.
func (nativeEmitter *emitter) spreadCopy(literal ir.ObjectLiteral, source string) string {
	copy := fmt.Sprintf("adamic_object_copy(%s)", source)
	if literal.SpreadReadiness != "" {
		copy = fmt.Sprintf("adamic_object_copy_checked(%s, %s)", source, cString(literal.SpreadReadiness))
	}
	if !literal.SpreadMaybeUndefined {
		return copy
	}
	return fmt.Sprintf(
		"(%s != NULL ? %s : adamic_object_construct(&%s))",
		source,
		copy,
		nativeEmitter.shape(emptyFields(literal)),
	)
}

// emptySpread gives the fields of the object spreadCopy made for an undefined source the value
// undefined has in each, absent as they stay: a new object's slots are zero, which is undefined only
// for a reference. In a program that reads by a run-time key, each also gets the representation byte
// a literal's field gets (objectLiteral), since dynamic_slot reads that byte first and a zero one
// names no storage (#2ncah99).
func (nativeEmitter *emitter) emptySpread(literal ir.ObjectLiteral, source string, object string) {
	if !literal.SpreadMaybeUndefined {
		return
	}
	lines := []string{}
	for index, field := range literal.Empty {
		if nativeEmitter.fieldTypesNeeded() {
			lines = append(lines, fmt.Sprintf(
				"\tadamic_object_field_types(%s)[%d] = %s;",
				object,
				index,
				fieldInitialRepresentation(field, "NULL"),
			))
		}
		if !field.Value.Type().IsReference() {
			lines = append(lines, fmt.Sprintf(
				"\t%s->slots[%d].%s = %s;",
				object,
				index,
				member(field.Value.Type()),
				slotted(field.Value.Type(), nativeEmitter.value(field.Value)),
			))
		}
	}
	if len(lines) == 0 {
		return
	}
	nativeEmitter.line("if (%s == NULL) {", source)
	for _, line := range lines {
		nativeEmitter.line("%s", line)
	}
	nativeEmitter.line("}")
}

// take emits a read of a field a reused spread replaces: moved out of the object when it's unique,
// since the literal writes over it and nothing else can see it, and retained otherwise.
func (nativeEmitter *emitter) take(property ir.Property) (string, bool) {
	if nativeEmitter.taking == nil || property.Optional || !property.Of.IsReference() || property.Of == ir.Union {
		return "", false
	}
	read, ok := variableRead(property.Object)
	if !ok || read.Local != nativeEmitter.taking.source || !nativeEmitter.taking.replaced[property.Name] {
		return "", false
	}
	object := nativeEmitter.variable(property.Object, read)
	slot := nativeEmitter.temporary()
	nativeEmitter.line(
		"adamic_value *%s = adamic_object_field(%s, %s, &%s);",
		slot,
		object,
		cString(property.Name),
		nativeEmitter.cache(),
	)
	value := nativeEmitter.own(property.Of, fmt.Sprintf(
		"(%s)(%s ? %s->reference : adamic_retain(%s->reference))",
		cType(property.Of),
		nativeEmitter.taking.unique,
		slot,
		slot,
	))
	nativeEmitter.line("if (%s) {", nativeEmitter.taking.unique)
	nativeEmitter.line("\t%s->reference = NULL;", slot)
	nativeEmitter.line("}")
	return value, true
}

// handOver evaluates an argument a consumed parameter takes, as a reference handed to the callee:
// moved out of its variable where the plan says nothing reads it after, a statement's temporary as
// it is, and anything else retained. A moved or handed-over temporary stays the statement's to let go
// of until every argument is evaluated (handedOver): an argument after it may throw, and then the call
// is never made.
func (nativeEmitter *emitter) handOver(argument ir.Expression) string {
	if read, ok := variableRead(argument); ok && nativeEmitter.reuse.moves[nativeEmitter.at][read.Local] {
		return nativeEmitter.moveOut(argument, read)
	}
	value := nativeEmitter.value(argument)
	if slices.Contains(nativeEmitter.owned, value) {
		return value
	}
	return retained(value)
}

// moveOut moves a variable's value out where it's read: into a temporary the statement owns, with
// the variable left `NULL` right there, so a release of the variable afterward, its scope's end or a
// way out of it, lets go of nothing, and the temporary is let go of with the statement's own, at its
// end or on a throw out of it, unless something takes it first. It is the move handOver makes into a
// consumed parameter, and the one a stored generator's one read makes into its consumer (#qk8rztp
// S2c-4-1, generatorMove): made at the read, so a path that never reaches the read still finds the
// value in the variable.
func (nativeEmitter *emitter) moveOut(expression ir.Expression, read ir.Read) string {
	variable := nativeEmitter.variable(expression, read)
	moved := nativeEmitter.temporary()
	nativeEmitter.line("%s %s = %s;", cType(read.Of), moved, variable)
	nativeEmitter.line("%s = NULL;", variable)
	nativeEmitter.owned = append(nativeEmitter.owned, moved)
	return moved
}

// handedOver gives up the statement's temporaries a call's consumed parameters take, once every
// argument is evaluated and the call is about to be made: the callee lets go of them from here.
func (nativeEmitter *emitter) handedOver(arguments []string) {
	for _, argument := range arguments {
		if index := slices.Index(nativeEmitter.owned, argument); index >= 0 {
			nativeEmitter.owned = slices.Delete(nativeEmitter.owned, index, index+1)
		}
	}
}

// mapped emits a map the plan reuses: when its array is unique, each result is written over the
// element it came from, in the array itself; otherwise a new array, as any map.
func (nativeEmitter *emitter) mapped(expression ir.ArrayMap) (string, bool) {
	if expression.ProgramRegion || nativeEmitter.graphTypes(expression.GraphTypes) {
		return "", false
	}
	read, ok := variableRead(expression.Array)
	if !ok || !nativeEmitter.reuse.arrays[nativeEmitter.at][read.Local] {
		return "", false
	}
	source := nativeEmitter.variable(expression.Array, read)
	unique := nativeEmitter.temporary()
	nativeEmitter.line("bool %s = %s;", unique, nativeEmitter.graphUnique(source))
	callback := nativeEmitter.value(expression.Callback)
	mapped := nativeEmitter.own(ir.Array, fmt.Sprintf(
		"(%s ? adamic_retain(%s) : adamic_array_make(%s->length, %s))",
		unique,
		source,
		source,
		arrayElement(expression.Result),
	))
	// The source array is the result now, perhaps of another element type (sameSlots), and says so.
	nativeEmitter.line("if (%s) {", unique)
	nativeEmitter.line("\t%s->element = %s;", mapped, arrayElement(expression.Result))
	nativeEmitter.line("}")
	count, index, result := nativeEmitter.temporary(), nativeEmitter.temporary(), nativeEmitter.temporary()
	nativeEmitter.line("size_t %s = %s->length;", count, source)
	nativeEmitter.line("for (size_t %s = 0; %s < %s; %s++) {", index, index, count, index)
	nativeEmitter.line("\tif (%s >= %s->length) {", index, source)
	nativeEmitter.line("\t\tstatic const char message[] = \"map: the array shrank while it was being mapped\";")
	nativeEmitter.line("\t\tadamic_panic(message, sizeof message - 1);")
	nativeEmitter.line("\t}")
	nativeEmitter.iteration(func(func()) {
		call := nativeEmitter.callbackCall(
			callback,
			expression.Callback,
			expression.CallbackType,
			[]ir.Type{expression.Element, ir.Number, ir.Array},
			fmt.Sprintf("%s->elements[%s]", source, index),
			fmt.Sprintf("{.number = (double)%s}", index),
			fmt.Sprintf("{.reference = %s}", source),
		)
		nativeEmitter.line("adamic_value %s = %s;", result, call)
		nativeEmitter.line("if (%s) {", unique)
		// The callback is done with the element it was handed: the result takes its place.
		if expression.Element.IsReference() {
			nativeEmitter.line("\tadamic_release(%s->elements[%s].reference);", source, index)
		}
		nativeEmitter.line("\t%s->elements[%s] = %s;", source, index, result)
		nativeEmitter.line("} else {")
		nativeEmitter.line("\tadamic_array_push(%s, %s);", mapped, result)
		nativeEmitter.line("}")
	})
	nativeEmitter.line("}")
	return mapped, true
}

// spreadArray emits an array literal the plan reuses, one that spreads a variable's array first:
// when that array is unique, the literal is the array itself, the rest appended to it; otherwise a
// new array, as any literal.
func (nativeEmitter *emitter) spreadArray(literal ir.ArrayLiteral) (string, bool) {
	if literal.ProgramRegion || nativeEmitter.graphTypes(literal.GraphTypes) {
		return "", false
	}
	if len(literal.Spread) == 0 || !literal.Spread[0] {
		return "", false
	}
	read, ok := variableRead(literal.Elements[0])
	if !ok || !nativeEmitter.reuse.arrays[nativeEmitter.at][read.Local] {
		return "", false
	}
	source := nativeEmitter.variable(literal.Elements[0], read)
	unique := nativeEmitter.temporary()
	nativeEmitter.line("bool %s = %s;", unique, nativeEmitter.graphUnique(source))
	array := nativeEmitter.own(ir.Array, fmt.Sprintf(
		"(%s ? adamic_retain(%s) : adamic_array_make(0, %s))",
		unique,
		source,
		arrayElement(literal.Element),
	))
	// The spread array is the literal now, perhaps of another element type, and says so.
	nativeEmitter.line("if (%s) {", unique)
	nativeEmitter.line("\t%s->element = %s;", array, arrayElement(literal.Element))
	nativeEmitter.line("} else {")
	nativeEmitter.line("\tadamic_array_append(%s, %s);", array, source)
	nativeEmitter.line("}")
	for index, element := range literal.Elements[1:] {
		value := nativeEmitter.value(element)
		switch {
		case literal.Spread[index+1]:
			nativeEmitter.line("adamic_array_append(%s, %s);", array, value)
		case literal.Element.IsReference():
			nativeEmitter.line("adamic_array_push(%s, (adamic_value){.reference = %s});", array, retained(value))
		default:
			nativeEmitter.line(
				"adamic_array_push(%s, (adamic_value){.%s = %s});",
				array,
				member(literal.Element),
				slotted(literal.Element, value),
			)
		}
	}
	return array, true
}
