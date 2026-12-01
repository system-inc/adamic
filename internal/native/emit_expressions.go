// Functions and declarations moved unchanged from emit.go.
package native

import (
	"fmt"
	"github.com/system-inc/adamic/internal/flow"
	"github.com/system-inc/adamic/internal/ir"
	"strconv"
	"strings"
)

// value emits what an expression needs evaluated first, in JavaScript's order, and returns a C
// expression that stays valid to the end of the statement.
func (e *emitter) evaluate(expression ir.Expression) string {
	switch expression := expression.(type) {
	case ir.ViewElement:
		return e.viewElement(expression)
	case ir.TypedArrayNew, ir.TypedArrayFill, ir.TypedArraySet, ir.TypedArraySubarray, ir.TypedArraySort:
		return e.typedArrayValue(expression)
	case ir.HasProperty:
		value := e.value(expression.Object)
		return e.snapshot(ir.Boolean, fmt.Sprintf("adamic_has_property(%s, %s)", value, cString(expression.Name)))
	case ir.DynamicProperty:
		value := e.value(expression.Object)
		return e.own(ir.Union, fmt.Sprintf("adamic_dynamic_property(%s, %s)", value, cString(expression.Name)))
	case ir.DynamicKeyedProperty:
		// The object, then the key, as Reflect.get's arguments are evaluated; both are borrowed for
		// the call, and the union it gives is owned (a getter's result, a retained slot or record value,
		// or a new box).
		value := e.value(expression.Object)
		key := e.value(expression.Key)
		classes := "NULL, 0"
		if rows := e.keyedClassRows(); len(rows) > 0 {
			classes = fmt.Sprintf("adamic_keyed_classes, %d", len(rows))
		}
		result := e.own(ir.Union, fmt.Sprintf("adamic_dynamic_property_keyed(%s, %s, %s)", value, key, classes))
		var statement ir.Statement = ir.Evaluate{Value: expression}
		if flow.CanThrow(e.program, &flow.Instruction{At: &statement, Expression: expression}) {
			e.checkThrown()
		}
		return result
	case ir.ProcessCall:
		return e.processCall(expression)
	case ir.NodeHostCall:
		return e.nodeHostCall(expression)
	case ir.NodeFSFile:
		return e.nodeFSFile(expression)
	case ir.NodeBufferCall:
		return e.nodeBufferCall(expression)
	case ir.PromiseValue:
		return e.promiseValue(expression)
	case ir.Await:
		panic("native: await was not exposed before state cutting")
	case ir.Yield:
		panic("native: yield was not exposed before state cutting")
	case ir.GeneratorNext:
		return e.generatorNext(expression)
	case ir.IteratorNext:
		return e.iteratorNext(expression)
	case ir.GeneratorDone:
		return e.snapshot(ir.Boolean, fmt.Sprintf("adamic_generator_done(%s)", generatorPointer(expression.Generator, e.value(expression.Generator))))
	case ir.IterableOf:
		// The generator itself, seen as the object an Iterable<T> slot holds: no retain, no release.
		// A stored generator's one read moves the frame out of its local into the statement's
		// temporary, let go of after the call, or by a later argument's throw before it (#qk8rztp
		// S2c-4-1).
		if read, isMove := generatorMove(expression.Value); isMove {
			return fmt.Sprintf("((adamic_object *)%s)", e.moveOut(expression.Value, read))
		}
		return fmt.Sprintf("((adamic_object *)%s)", e.value(expression.Value))
	case ir.IsGenerator:
		return e.snapshot(ir.Boolean, fmt.Sprintf("adamic_generator_is(%s)", e.value(expression.Value)))
	case ir.IsCollectionIterator:
		return e.snapshot(ir.Boolean, fmt.Sprintf("adamic_collection_iterator_is(%s)", e.value(expression.Value)))
	case ir.IsRegExpGroups:
		return e.snapshot(ir.Boolean, fmt.Sprintf("adamic_regexp_groups_is(%s)", e.value(expression.Value)))
	case ir.ObjectTag:
		// An immortal literal, so it's neither owned nor released, as BooleanToString's isn't.
		return e.snapshot(ir.String, fmt.Sprintf("adamic_object_to_string((const void *)(%s))", e.value(expression.Value)))
	case ir.RegExpNew:
		for _, argument := range expression.Arguments {
			e.value(argument)
		}
		return e.own(ir.Object, fmt.Sprintf("adamic_regex_new(&%s, &%s, &%s)", e.regexName(expression.Index), stringName(e.program.Strings[expression.Source]), stringName(e.program.Strings[expression.Flags])))
	case ir.RegExpCall:
		return e.regexCall(expression)
	case ir.RegExpGroup:
		object := e.value(expression.Object)
		value := fmt.Sprintf("(%s)adamic_regex_group_lookup(%s, %s, %t)", cType(expression.Of), object, cString(expression.Name), expression.Optional)
		return e.own(expression.Of, "adamic_retain("+value+")")
	case ir.RegExpProperty:
		return e.regexProperty(expression)
	case ir.Null:
		return "NULL"
	case ir.IsNull:
		// A present/value pair represents a scalar or undefined.
		if expression.AlwaysFalse || expression.Value.Type().IsMaybe() {
			e.value(expression.Value)
			return "false"
		}
		if expression.Value.Type() == ir.Union {
			return fmt.Sprintf("(%s == &adamic_null)", e.value(expression.Value))
		}
		return fmt.Sprintf("(%s == NULL)", e.value(expression.Value))
	case ir.NumberConstant:
		return cNumber(expression.Value)
	case ir.BooleanConstant:
		return strconv.FormatBool(expression.Value)
	case ir.StringConstant:
		return "&" + stringName(e.program.Strings[expression.Index])
	case ir.Read:
		return e.read(expression)
	case ir.Truthy:
		if present, ok := e.optionalFunctionPresence(expression.Value); ok {
			return present
		}
		return e.toBoolean(expression.Value.Type(), e.value(expression.Value))
	case ir.Void:
		e.line("(void)%s;", e.value(expression.Value))
		if expression.Type().IsMaybe() {
			return zero(expression.Type())
		}
		return "NULL"
	case ir.Comma:
		e.line("(void)%s;", e.value(expression.Left))
		return e.value(expression.Right)
	case ir.Effects:
		return e.effects(expression)
	case ir.LogicalAssignment:
		return e.logicalAssignment(expression)
	case ir.Logical:
		return e.logicalValue(expression)
	case ir.Unary:
		operand := e.value(expression.Operand)
		switch expression.Operator {
		case ir.Negate:
			return "(-" + operand + ")"
		case ir.Plus:
			return "(+" + operand + ")"
		case ir.Not:
			return "(!" + operand + ")"
		case ir.BitNot:
			return "adamic_bitwise_not(" + operand + ")"
		}
	case ir.Binary:
		if expression.Operator == ir.And || expression.Operator == ir.Or {
			return e.logical(expression)
		}
		return e.binary(expression.Operator, expression.Left.Type(), e.value(expression.Left), e.value(expression.Right))
	case ir.Call:
		if expression.Accessor != "" {
			result := e.accessorCall(expression)
			if e.program.CallMayThrow(expression) {
				e.checkThrown()
			}
			return result
		}
		region := e.regionFor(expression)
		arguments := e.arguments(expression)
		call := e.callCode(expression, arguments)
		var result string
		switch {
		case region != "":
			// What it returns is in that region: no count to own (region.go).
			result = e.regionValue(fmt.Sprintf("%s(%s)", e.regionFunctionName(expression.Function), strings.Join(append([]string{region}, arguments...), ", ")))
		case expression.Returns.IsReference():
			result = e.own(expression.Returns, call)
		default:
			result = e.temporary()
			e.line("%s %s = %s;", cType(expression.Returns), result, call)
		}
		if e.program.CallMayThrow(expression) {
			// A throw left the call: the result is the zero value it returned, owned like any.
			e.checkThrown()
		}
		return result
	case ir.HasAccessor:
		return e.snapshot(ir.Boolean, fmt.Sprintf("adamic_accessor_find(%s, %s) != NULL", e.value(expression.Object), cString(expression.Name)))
	case ir.InstanceOf:
		value := e.value(expression.Value)
		if !expression.Value.Type().IsReference() {
			e.line("(void)%s;", value)
			return e.snapshot(ir.Boolean, "false")
		}
		if expression.Exact {
			return e.snapshot(ir.Boolean, fmt.Sprintf("(%s != NULL && ((adamic_object *)%s)->class == &%s)", value, value, e.className(expression.Class)))
		}
		return e.snapshot(ir.Boolean, fmt.Sprintf("adamic_instanceof(%s, &%s)", value, e.className(expression.Class)))
	case ir.NumberToString:
		return e.own(ir.String, fmt.Sprintf("adamic_string_from_number(%s)", e.value(expression.Value)))
	case ir.BooleanToString:
		return fmt.Sprintf("((%s) ? &adamic_string_true : &adamic_string_false)", e.value(expression.Value))
	case ir.Concat:
		parts := make([]string, 0, len(expression.Parts))
		for _, part := range expression.Parts {
			parts = append(parts, e.value(part))
		}
		result := e.own(ir.String, fmt.Sprintf("adamic_string_concat(%d, (adamic_string *const[]){%s})", len(parts), strings.Join(parts, ", ")))
		// Past V8's longest, a RangeError is pending and the result empty, let go with the rest.
		if ir.StringLengthMayThrow(expression) {
			e.checkThrown()
		}
		return result
	case ir.Conditional:
		return e.conditional(expression)
	case ir.ObjectLiteral:
		return e.objectLiteral(expression)
	case ir.PhantomMember:
		return e.phantomMember(expression)
	case ir.Property:
		if expression.MethodTruthiness || expression.SlotDefined {
			object := e.snapshot(ir.Object, e.value(expression.Object))
			test := "adamic_object_method_truthy"
			if expression.SlotDefined {
				test = "adamic_object_slot_defined"
			}
			read := fmt.Sprintf("%s(%s, %s, &%s)", test, object, cString(expression.Name), e.cache())
			if expression.Optional {
				read = fmt.Sprintf("(%s != NULL && (adamic_heap *)%s != &adamic_null && %s)", object, object, read)
			}
			return e.snapshot(ir.Boolean, read)
		}
		if expression.Object.Type() == ir.Array {
			return e.nodeArrayProperty(expression)
		}
		if expression.View != "" {
			return e.viewField(expression)
		}
		if expression.Readiness == "" {
			if taken, ok := e.take(expression); ok {
				return taken
			}
		}
		lent := e.lendable && lendable(expression.Of) && !expression.Optional
		object := e.value(expression.Object)
		// Only a read that loads through the slot takes readFieldSlot's guard and the field cache its miss
		// needs. A readiness, maybe or absent read goes by its own road below and the slot is discarded, so
		// it's fieldSlot's, whose bare uniform slot declares no cache.
		var slot string
		if expression.Readiness == "" && !expression.Of.IsMaybe() && !expression.Absent {
			slot = e.readFieldSlot(object, expression.Name, expression.Class)
		} else {
			slot = e.fieldSlot(object, expression.Name, expression.Class)
		}
		if expression.Readiness != "" {
			slot = fmt.Sprintf("adamic_object_read(%s, %s, &%s, %s)", object, cString(expression.Name), e.cache(), cString(expression.Readiness))
			if expression.Optional {
				slot = fmt.Sprintf("(%s == NULL ? NULL : %s)", object, slot)
			}
		}
		field := unslotted(expression.Of, fmt.Sprintf("%s->%s", slot, member(expression.Of)))
		if expression.Of.IsMaybe() {
			if expression.Readiness != "" && !expression.Absent {
				e.line("(void)%s;", slot)
			}
			field = fmt.Sprintf("adamic_object_maybe_number(%s, %s, &%s)", object, cString(expression.Name), e.cache())
			if expression.Of == ir.MaybeBoolean {
				field = fmt.Sprintf("adamic_object_maybe_boolean(%s, %s, &%s)", object, cString(expression.Name), e.cache())
			}
		}
		if expression.Absent {
			slot := e.temporary()
			lookup := fmt.Sprintf("adamic_object_optional_field(%s, %s, &%s)", object, cString(expression.Name), e.cache())
			if expression.Optional {
				lookup = fmt.Sprintf("(%s == NULL ? NULL : %s)", object, lookup)
			}
			e.line("adamic_value *%s = %s;", slot, lookup)
			if expression.Readiness != "" {
				e.line("if (%s != NULL) {", slot)
				e.line("\t(void)adamic_object_read(%s, %s, &%s, %s);", object, cString(expression.Name), e.cache(), cString(expression.Readiness))
				e.line("}")
			}
			undefined := "NULL"
			if expression.Of.IsMaybe() {
				undefined = zero(expression.Of)
			}
			present := unslotted(expression.Of, fmt.Sprintf("%s->%s", slot, member(expression.Of)))
			if expression.Of.IsMaybe() {
				present = field
			}
			field = fmt.Sprintf("(%s == NULL ? %s : %s)", slot, undefined, present)
		}
		if expression.Of.IsMaybe() && expression.Optional {
			return e.snapshot(expression.Of, fmt.Sprintf("(%s == NULL ? %s : %s)", object, zero(expression.Of), field))
		}
		if expression.Of.IsReference() {
			// A field holds a reference as void *; read through the type the checker proved.
			field = fmt.Sprintf("((%s)%s)", cType(expression.Of), field)
		}
		if expression.Optional && expression.Type().IsMaybe() {
			return e.snapshot(expression.Type(), fmt.Sprintf("(%s == NULL ? %s : %s)", object, zero(expression.Type()), maybe(expression.Type(), field)))
		}
		if expression.Optional {
			field = fmt.Sprintf("(%s == NULL ? NULL : %s)", object, field)
		}
		// Read now, when JavaScript reads it: a call later in the statement may write the field. A
		// reference is retained, so that write can't free it from under its reader, unless nothing
		// can run before it's used (borrow.go).
		if lent {
			e.self = true
			return e.snapshot(expression.Of, field)
		}
		if expression.Of.IsReference() {
			return e.own(expression.Of, fmt.Sprintf("adamic_retain(%s)", field))
		}
		return e.snapshot(expression.Of, field)
	case ir.Undefined:
		return "NULL"
	case ir.IsUndefined:
		if present, ok := e.optionalFunctionPresence(expression.Value); ok {
			return "(!" + present + ")"
		}
		if expression.Value.Type().IsMaybe() {
			return fmt.Sprintf("(!(%s).present)", e.value(expression.Value))
		}
		return fmt.Sprintf("(%s == NULL)", e.value(expression.Value))
	case ir.Unwrap:
		if expression.Proven {
			return fmt.Sprintf("(%s).%s", e.value(expression.Value), member(expression.Type()))
		}
		// The checker narrowed undefined away, but a call since may have put it back (ir.Unwrap).
		value := e.snapshot(expression.Value.Type(), e.value(expression.Value))
		e.line("if (!%s.present) {", value)
		e.line("\tstatic const char message[] = %s;", cArray(narrowedAwayMessage))
		e.line("\tadamic_panic(message, sizeof message - 1);")
		e.line("}")
		return fmt.Sprintf("(%s).%s", value, member(expression.Type()))
	case ir.Defined:
		value := e.value(expression.Value)
		e.checkDefined(value, expression.Message)
		return value
	case ir.MaybeOf:
		if expression.Value == nil {
			return zero(expression.Of)
		}
		return maybe(expression.Of, e.value(expression.Value))
	case ir.MaybeToString:
		return e.maybeToString(expression.Value)
	case ir.Box:
		return e.box(expression.Value)
	case ir.MakeError:
		return e.makeError(expression)
	case ir.WeakOf:
		return e.own(ir.Weak, fmt.Sprintf("adamic_weak_of(%s)", e.value(expression.Value)))
	case ir.WeakTarget:
		target := "adamic_weak_target"
		if expression.Present {
			target = "adamic_weak_target_present"
		}
		// Retained, as any reference read out of a slot is: a call later in the statement may let go
		// of the last strong holder.
		return e.own(expression.To, fmt.Sprintf("(%s)adamic_retain(%s(%s))", cType(expression.To), target, e.value(expression.Value)))
	case ir.Narrow:
		return e.narrow(expression)
	case ir.ArrayIsArray:
		value := e.snapshot(ir.Union, e.value(expression.Value))
		return fmt.Sprintf("(%s != NULL && %s->kind == adamic_kind_array)", value, value)
	case ir.RecordStorage:
		// A record of numbers or booleans keeps its values unboxed, which a read by key into a union
		// would take for pointers. Only an entries record, whose values are references, is seen
		// through a fixed type (lower's recordStorageView), so another here is a road lowering missed.
		object := e.snapshot(ir.Object, e.value(expression.Value))
		const scalars = "compiler bug: a record of numbers or booleans reached a weak field read"
		e.line("if (adamic_record_is(%s) && adamic_record_values(%s) != adamic_field_reference) adamic_panic(%s, %d);", object, object, cString(scalars), len(scalars))
		return fmt.Sprintf("adamic_record_is(%s)", object)
	case ir.TypeOf:
		return e.typeOf(expression)
	case ir.UnionToString:
		return e.own(ir.String, fmt.Sprintf("adamic_union_to_string(%s)", e.value(expression.Value)))
	case ir.UnknownKind:
		return e.snapshot(ir.Number, fmt.Sprintf("adamic_union_kind((const adamic_heap *)(%s))", e.value(expression.Value)))
	case ir.OwnFunction:
		return e.snapshot(ir.Boolean, fmt.Sprintf("adamic_object_own_function((const adamic_heap *)(%s), %s)", e.value(expression.Object), cString(expression.Name)))
	case ir.ErrorToString:
		return e.own(ir.String, fmt.Sprintf("adamic_error_to_string((const adamic_object *)(%s))", e.value(expression.Value)))
	case ir.ArrayOfScalars:
		return e.snapshot(ir.Boolean, fmt.Sprintf("adamic_array_of_scalars((const adamic_heap *)(%s))", e.value(expression.Array)))
	case ir.JoinEnter:
		return e.snapshot(ir.Boolean, fmt.Sprintf("adamic_join_enter((const adamic_heap *)(%s))", e.value(expression.Array)))
	case ir.JoinLeave:
		return "adamic_join_leave()"
	case ir.Coalesce:
		return e.coalesce(expression)
	case ir.StringLength:
		if expression.Optional {
			text := e.value(expression.Value)
			return e.snapshot(ir.MaybeNumber, fmt.Sprintf("(%s == NULL ? %s : (adamic_maybe_number){true, adamic_string_length(%s)})", text, zero(ir.MaybeNumber), text))
		}
		return fmt.Sprintf("adamic_string_length(%s)", e.value(expression.Value))
	case ir.CharCodeAt:
		value := e.value(expression.Value)
		index := e.value(expression.Index)
		return fmt.Sprintf("adamic_string_char_code_at(%s, %s)", value, index)
	case ir.ObjectKeys, ir.ClosureSelf, ir.LibraryGlobal:
		return e.libraryLanguageValue(expression)
	case ir.BoundMethod:
		return e.boundMethod(expression)
	case ir.BoundClosure:
		closure := e.makeClosure(ir.MakeClosure{Function: expression.Function, ProgramRegion: expression.ProgramRegion}, true, expression.GraphTypes)
		target := e.temporary()
		e.line("const adamic_closure *%s = %s->cells[0]->value.reference;", target, closure)
		// For a class-method entry, the bind factory captures NULL in cells[0],
		// with the entry stored separately in bound_method_storage. Other targets
		// are closures from adamic_object_callee or the ordinary function operand.
		// boundLengthMethodEntry refuses observations of entry-backed bindings.
		e.line("if (%s != NULL) %s->source_length = %s->source_length > %d ? %s->source_length - %d : 0;", target, closure, target, expression.Fixed, target, expression.Fixed)
		return closure
	case ir.MakeClosure:
		return e.makeClosure(expression, false, nil)
	case ir.CallClosure:
		property, check, isMethod := ir.MethodCallee(expression.Closure)
		if !isMethod {
			return e.callThrough(expression, e.value(expression.Closure), "")
		}
		if check != nil && property.Optional {
			// lower's callClosure keeps a checked o?.m() on the plain road.
			panic("compiler bug: a checked method callee read through ?.")
		}
		// object.name(...) through an interface, checked or not (ir.MethodCallee). The object stays
		// alive for the call though an argument may write where it was read from: a call lends nothing
		// (borrow.go), so a read of a global, a captured variable, a field or an element is retained
		// when it's read, and a local can't be written in the middle of an expression.
		receiver := e.value(property.Object)
		if !property.Optional {
			return e.callThrough(expression, "", receiver)
		}
		// object?.name(...): undefined, the method not looked up and the arguments not evaluated,
		// where the object is undefined, as JavaScript's chain stops there. object?.name?.(...) is this
		// around callThrough's optional call (optionalCallThrough); null is NULL in an object's slot too.
		text, value, owned := e.asideWith(func() string { return e.callThrough(expression, "", receiver) })
		result := "0"
		if expression.Returns != 0 {
			// Undefined: NULL for a reference, which zero isn't for a string.
			undefined := "NULL"
			if !expression.Returns.IsReference() {
				undefined = zero(expression.Returns)
			}
			result = e.temporary()
			e.line("%s %s = %s;", cType(expression.Returns), result, undefined)
		}
		e.line("if (%s != NULL) {", receiver)
		e.out.WriteString(text)
		e.indent++
		switch {
		case expression.Returns == 0:
		case expression.Returns.IsReference():
			e.line("%s = %s;", result, retained(value))
		default:
			e.line("%s = %s;", result, value)
		}
		for index := len(owned) - 1; index >= 0; index-- {
			e.line("adamic_release(%s);", owned[index])
		}
		e.indent--
		e.line("}")
		if expression.Returns.IsReference() {
			e.owned = append(e.owned, result)
		}
		return result
	case ir.ArrayMap:
		if expression.ElementCheck == nil {
			if mapped, ok := e.mapped(expression); ok {
				return mapped
			}
		}
		source := e.temporary()
		e.line("adamic_array *%s = %s;", source, e.value(expression.Array))
		callback := e.value(expression.Callback)
		mapped := e.own(ir.Array, fmt.Sprintf("adamic_array_make(%s->length, %s)", source, arrayElement(expression.Result)))
		e.adoptGraph(mapped, "sizeof *"+mapped, e.graphTypes(expression.GraphTypes) && !expression.ProgramRegion)
		e.adoptProgram(mapped, "sizeof *"+mapped, expression.ProgramRegion)
		count, index := e.temporary(), e.temporary()
		// The length is read once, as JavaScript's map does; an array the callback shrinks is a
		// panic here rather than JavaScript's holes, which 0.1 has no way to hold.
		e.line("size_t %s = %s->length;", count, source)
		e.line("for (size_t %s = 0; %s < %s; %s++) {", index, index, count, index)
		e.line("\tif (%s >= %s->length) {", index, source)
		e.line("\t\tstatic const char message[] = \"map: the array shrank while it was being mapped\";")
		e.line("\t\tadamic_panic(message, sizeof message - 1);")
		e.line("\t}")
		e.iteration(func(func()) {
			element := e.temporary()
			input := fmt.Sprintf("%s->elements[%s]", source, index)
			checked := ""
			if expression.ElementCheck != nil {
				checked = e.temporary()
				e.line("adamic_value %s = %s.payload;", checked, e.checkedElement(expression.ElementCheck, source, index, false, expression.Element))
				input = checked
			}
			call := e.callbackCall(callback, expression.Callback, expression.CallbackType, []ir.Type{expression.Element, ir.Number, ir.Array}, input, fmt.Sprintf("{.number = (double)%s}", index), fmt.Sprintf("{.reference = %s}", source))
			e.line("adamic_value %s = %s;", element, call)
			if checked != "" && expression.Element.IsReference() {
				e.line("adamic_release(%s.reference);", checked)
			}
			// What's mapped so far is the statement's, let go with its temporaries.
			e.closureThrown()
			if e.graphTypes(expression.GraphTypes) && expression.Result.IsReference() {
				e.line("%s.reference = adamic_graph_take(%s, %s.reference);", element, mapped, element)
			}
			// The callback's result comes back owned, and the array takes it as it is: it was never
			// the iteration's.
			e.line("adamic_array_push(%s, %s);", mapped, element)
		})
		e.line("}")
		return mapped
	case ir.ArrayVisit:
		return e.arrayVisit(expression)
	case ir.ArrayReduce:
		return e.arrayReduce(expression)
	case ir.ArraySearch:
		return e.libraryArraySearch(expression)
	case ir.ArrayFill:
		if expression.Array == nil {
			length := e.value(expression.Length)
			value := e.value(expression.Value)
			filled := fmt.Sprintf("adamic_array_filled(%s, %s, %s)", length, borrowed(expression.Element, value), arrayElement(expression.Element))
			if expression.MayThrow() {
				// A length out of range leaves a RangeError pending and makes no array, tested before
				// there's one to own.
				made := e.temporary()
				e.line("adamic_array *%s = %s;", made, filled)
				e.checkThrown()
				filled = made
			}
			return e.programArray(e.graphArray(filled, expression.GraphTypes, expression.ProgramRegion), expression.ProgramRegion)
		}
		array := e.value(expression.Array)
		value := e.value(expression.Value)
		start, end := "0.0", "0.0"
		if expression.Start != nil {
			start = e.value(expression.Start)
		}
		if expression.End != nil {
			end = e.value(expression.End)
		}
		e.line("adamic_array_fill(%s, %s, %s, %s, %t, %t);", array, borrowed(expression.Element, value), start, end, expression.Start != nil, expression.End != nil)
		return array
	case ir.ArraySplice:
		return e.programArray(e.graphArray(fmt.Sprintf("adamic_array_splice(%s, %s)", e.spliceArguments(expression), arrayElement(expression.Element)), expression.GraphTypes, expression.ProgramRegion), expression.ProgramRegion)
	case ir.ArrayFrom:
		return e.arrayFrom(expression)
	case ir.ArrayReverse:
		array := e.value(expression.Array)
		e.line("adamic_array_reverse(%s);", array)
		return array
	case ir.ArrayConcat:
		arrays := []string{e.value(expression.Array)}
		for _, other := range expression.Others {
			arrays = append(arrays, e.value(other))
		}
		return e.programArray(e.graphArray(fmt.Sprintf("adamic_array_concat(%d, (adamic_array *const[]){%s}, %s)", len(arrays), strings.Join(arrays, ", "), arrayElement(expression.Element)), expression.GraphTypes, expression.ProgramRegion), expression.ProgramRegion)
	case ir.CheckedCast:
		object := e.temporary()
		e.line("adamic_object *%s = %s;", object, e.value(expression.Value))
		field := fmt.Sprintf("adamic_object_field(%s, %s, &%s)->%s", object, cString(expression.Field), e.cache(), member(expression.FieldType))
		if expression.CheckedFields {
			slot := e.temporary()
			e.line("adamic_value %s = adamic_object_view(%s, %s, &%s, %d, %s, %s);", slot, object, cString(expression.Field), e.cache(), expression.FieldType, cString(map[ir.Type]string{ir.Number: "number", ir.Boolean: "boolean", ir.String: "string"}[expression.FieldType]), cString(expression.Field))
			field = fmt.Sprintf("%s.%s", slot, member(expression.FieldType))
		}
		if expression.FieldType.IsReference() {
			field = fmt.Sprintf("((%s)%s)", cType(expression.FieldType), field)
		}
		tests := []string{}
		for _, allowed := range expression.Allowed {
			tests = append(tests, e.binary(ir.Equal, expression.FieldType, field, e.value(allowed)))
		}
		e.line("if (!(%s)) {", strings.Join(tests, " || "))
		e.line("\tstatic const char message[] = %s;", cArray(expression.Message))
		e.line("\tadamic_panic(message, sizeof message - 1);")
		e.line("}")
		return object
	case ir.ArrayIndex:
		if expression.Array.Type().IsTypedArray() {
			array := e.value(expression.Array)
			index := e.value(expression.Index)
			lookup := "adamic_typed_array_get"
			if read, isRead := expression.Index.(ir.Read); isRead && e.integerCounter(read.Local) {
				lookup, index = "adamic_typed_array_get_integer", e.localName(read.Local)
			}
			return e.snapshot(ir.MaybeNumber, fmt.Sprintf("%s(%s, %s)", lookup, array, index))
		}
		slot := e.arrayIndexSlot(expression)
		if expression.Type().IsMaybe() {
			return e.snapshot(expression.Type(), maybeSlot(expression.Element, slot))
		}
		// Retained, so a write later in the statement can't free it from under its reader.
		return e.own(expression.Element, fmt.Sprintf("%s == NULL ? NULL : (%s)adamic_retain(%s->reference)", slot, cType(expression.Element), slot))
	case ir.ArrayPop:
		array := e.temporary()
		e.line("adamic_array *%s = %s;", array, e.value(expression.Array))
		if expression.Type().IsMaybe() {
			popped := fmt.Sprintf("%s->elements[--%s->length].%s", array, array, member(expression.Element))
			if expression.Element == ir.MaybeNumber {
				popped = unslotted(ir.MaybeNumber, popped)
			} else {
				popped = maybe(expression.Type(), popped)
			}
			return e.snapshot(expression.Type(), fmt.Sprintf("%s->length == 0 ? %s : %s", array, zero(expression.Type()), popped))
		}
		// The array's reference to the element becomes the statement's.
		popped := fmt.Sprintf("%s->elements[--%s->length].%s", array, array, member(expression.Element))
		if len(e.program.GraphTypes) != 0 {
			popped = fmt.Sprintf("adamic_graph_escape(%s, %s)", array, popped)
		}
		return e.own(expression.Element, fmt.Sprintf("%s->length == 0 ? NULL : %s", array, popped))
	case ir.MapEntries:
		pair := e.shapeOf([]string{"0", "1"}, []ir.Type{expression.KeyType, expression.ValueType})
		// map.c writes no representation bytes into a pair, so a run-time key read boxes a scalar slot
		// by the shape's registered types (union.c's keyed_tuple_slot), registered here as a literal's
		// are, not only once some literal of the same shape has been made.
		if e.dynamicProperties() {
			e.line("adamic_register_shape_types(&%s_metadata);", pair)
		}
		// A pair whose tuple type is a graph type is adopted as it's made, by its own plan (#dps0kp6),
		// unless the array goes to the Program region, which holds no graph member as MakeClosure's arm
		// keeps none.
		entries := "adamic_map_entries"
		if e.graphTypes(expression.PairGraphTypes) && !expression.ProgramRegion {
			entries = "adamic_map_entries_planned"
		}
		return e.programArray(e.graphArray(fmt.Sprintf("%s(%s, &%s)", entries, e.value(expression.Map), pair), expression.GraphTypes, expression.ProgramRegion), expression.ProgramRegion)
	case ir.ArraySlice:
		array := e.value(expression.Array)
		arguments := []string{"0.0", "0.0"}
		for index, argument := range expression.Arguments {
			arguments[index] = e.value(argument)
		}
		return e.programArray(e.graphArray(fmt.Sprintf("adamic_array_slice(%s, %s, %s, %t, %s)", array, arguments[0], arguments[1], len(expression.Arguments) == 2, arrayElement(expression.Element)), expression.GraphTypes, expression.ProgramRegion), expression.ProgramRegion)
	case ir.ArraySort:
		array := e.value(expression.Array)
		sort := "adamic_array_sort"
		if expression.Element == ir.MaybeNumber {
			sort = "adamic_array_sort_undefined_last"
		}
		// A comparator that throws stops the sort, which leaves the array as it was, as V8's does
		// (sort.c), and the throw goes on from here.
		if expression.Callback != nil {
			e.line("%s(%s, %s, %s);", sort, array, e.closureComparator(expression), e.value(expression.Callback))
			e.closureThrown()
			return array
		}
		e.line("%s(%s, %s, NULL);", sort, array, e.comparator(expression))
		if e.program.ClosureMayThrow(expression) {
			e.checkThrown()
		}
		return array
	case ir.CodePoints:
		return e.own(ir.Array, fmt.Sprintf("adamic_string_code_points(%s)", e.value(expression.Value)))
	case ir.StringIndex:
		value := e.value(expression.Value)
		index := e.value(expression.Index)
		return e.own(ir.String, fmt.Sprintf("adamic_string_at(%s, %s)", value, index))
	case ir.StringCall:
		return e.stringCall(expression)
	case ir.Trim:
		return e.own(ir.String, fmt.Sprintf("adamic_string_trim(%s)", e.value(expression.Value)))
	case ir.StringIterator:
		return e.own(ir.Object, fmt.Sprintf("adamic_string_iterator(%s)", e.value(expression.Value)))
	case ir.CollectionIterator:
		return e.collectionIterator(expression)
	case ir.IntlCollatorCompareValue:
		// The collator is borrowed for the read; its #compare closure comes back owned (library_intl.c).
		return e.own(ir.Closure, fmt.Sprintf("adamic_intl_collator_compare(%s)", e.value(expression.Collator)))
	case ir.IntlCollatorNew:
		// The locale is borrowed for the call; the collator, and the compare closure it holds, come
		// back owned (library_intl.c).
		return e.own(ir.Object, fmt.Sprintf("adamic_intl_collator_new(%s)", e.value(expression.Locale)))
	case ir.MapNew:
		entries := make([][2]string, 0, len(expression.Entries))
		for _, entry := range expression.Entries {
			entries = append(entries, [2]string{e.value(entry[0]), e.value(entry[1])})
		}
		var pairs string
		if expression.Pairs != nil {
			pairs = e.value(expression.Pairs)
		}
		created := e.own(ir.Map, newMap(expression.Key, expression.Value.IsReference()))
		e.adoptGraph(created, "sizeof *"+created, e.graphTypes(expression.GraphTypes) && !expression.ProgramRegion)
		e.adoptProgram(created, "sizeof *"+created, expression.ProgramRegion)
		for _, entry := range entries {
			e.line("adamic_map_set(%s, %s, %s);", created, e.heldIn(created, expression.Key, entry[0]), e.heldIn(created, expression.Value, entry[1]))
		}
		if expression.Pairs != nil {
			e.line("adamic_map_add_pairs(%s, %s);", created, pairs)
		}
		return created
	case ir.MapKeys:
		return e.programArray(e.graphArray(fmt.Sprintf("adamic_map_keys(%s, %s)", e.value(expression.Map), arrayElement(expression.Key)), expression.GraphTypes, expression.ProgramRegion), expression.ProgramRegion)
	case ir.MapValues:
		return e.programArray(e.graphArray(fmt.Sprintf("adamic_map_values(%s, %s)", e.value(expression.Map), arrayElement(expression.Value)), expression.GraphTypes, expression.ProgramRegion), expression.ProgramRegion)
	case ir.MapClear:
		e.line("adamic_map_clear(%s);", e.value(expression.Map))
		return "0"
	case ir.MapForEach:
		return e.mapForEach(expression)
	case ir.SetNew:
		var values string
		if expression.Values != nil {
			values = e.value(expression.Values)
		}
		created := e.own(ir.Map, newMap(expression.Element, false))
		e.adoptGraph(created, "sizeof *"+created, e.graphTypes(expression.GraphTypes) && !expression.ProgramRegion)
		e.adoptProgram(created, "sizeof *"+created, expression.ProgramRegion)
		if expression.Values != nil {
			e.line("adamic_set_add_all(%s, %s);", created, values)
		}
		return created
	case ir.SetAdd:
		set := e.value(expression.Set)
		value := e.value(expression.Value)
		e.line("adamic_map_set(%s, %s, (adamic_value){.number = 0});", set, e.heldIn(set, expression.Element, value))
		return set
	case ir.SetValues:
		return e.programArray(e.graphArray(fmt.Sprintf("adamic_set_values(%s, %s)", e.value(expression.Set), arrayElement(expression.Element)), expression.GraphTypes, expression.ProgramRegion), expression.ProgramRegion)
	case ir.MapGet:
		slot := e.mapGetSlot(expression)
		if expression.Type().IsMaybe() {
			return e.snapshot(expression.Type(), maybeSlot(expression.ValueType, slot))
		}
		// Retained, so a set later in the same statement can't free it from under its reader.
		return e.own(expression.ValueType, fmt.Sprintf("%s == NULL ? NULL : adamic_retain(%s->%s)", slot, slot, member(expression.ValueType)))
	case ir.MapSet:
		object := e.value(expression.Map)
		key := e.value(expression.Key)
		value := e.value(expression.Value)
		e.line("adamic_map_set(%s, %s, %s);", object, e.heldIn(object, expression.KeyType, key), e.heldIn(object, expression.ValueType, value))
		return object
	case ir.MapHas:
		object := e.value(expression.Map)
		key := e.value(expression.Key)
		return e.snapshot(ir.Boolean, fmt.Sprintf("(adamic_map_get(%s, %s) != NULL)", object, borrowed(expression.KeyType, key)))
	case ir.MapDelete:
		object := e.value(expression.Map)
		key := e.value(expression.Key)
		result := e.temporary()
		e.line("bool %s = adamic_map_delete(%s, %s);", result, object, borrowed(expression.KeyType, key))
		return result
	case ir.MapSize:
		return e.snapshot(ir.Number, fmt.Sprintf("(double)%s->count", e.value(expression.Map)))
	case ir.WeakCollectionNew:
		// Never adopted into a graph or a Program region: its keys' handles name it by address
		// (weak_collection.c), which a move would leave naming freed memory.
		return e.own(ir.WeakCollection, fmt.Sprintf("adamic_weak_map_new(%t, %t)", expression.Set, expression.Value.IsReference()))
	case ir.WeakSetAdd:
		// adamic_weak_key makes the key's handle if it has none and hands it over retained, and the store
		// takes that count for the entry (or lets it go, the key already in): the key itself is borrowed
		// and keeps no count from the set. A set keeps no value, so it's stored as nothing.
		set := e.value(expression.Set)
		key := e.value(expression.Key)
		e.line("adamic_weak_map_store(%s, adamic_weak_key(%s), (adamic_value){0});", set, key)
		return set
	case ir.WeakMapSet:
		// The key is borrowed, as add's is: adamic_weak_key hands over its handle retained, and the store
		// takes that count for the entry (or lets it go, the key already in). The store takes the value's
		// count too (weak_collection.c), so a string is retained for it, the map's own until the entry goes
		// or is replaced, and a number or a boolean is held in its slot. The map is new'd with
		// value_is_reference true exactly when its values are strings, so its free and forget let go of them.
		collection := e.value(expression.Map)
		key := e.value(expression.Key)
		value := e.value(expression.Value)
		held := borrowed(expression.ValueType, value)
		if expression.ValueType.IsReference() {
			held = fmt.Sprintf("(adamic_value){.reference = %s}", retained(value))
		}
		e.line("adamic_weak_map_store(%s, adamic_weak_key(%s), %s);", collection, key, held)
		return collection
	case ir.WeakMapGet:
		// A missing handle or a missing entry is undefined, read from the slot as Map's get reads its own: a
		// number or a boolean as a Maybe pair, a string as itself, retained, since the map's is borrowed and a
		// set or a freed key later in the statement could let go of it from under its reader.
		slot := e.weakMapGetSlot(expression)
		if expression.Type().IsMaybe() {
			return e.snapshot(expression.Type(), maybeSlot(expression.ValueType, slot))
		}
		return e.own(expression.ValueType, fmt.Sprintf("%s == NULL ? NULL : adamic_retain(%s->reference)", slot, slot))
	case ir.WeakCollectionHas:
		// A key with no handle was never in any collection: adamic_weak_key_find gives NULL, which the
		// lookup answers false.
		collection := e.value(expression.Collection)
		key := e.value(expression.Key)
		return e.snapshot(ir.Boolean, fmt.Sprintf("adamic_weak_map_lookup(%s, adamic_weak_key_find(%s), NULL)", collection, key))
	case ir.WeakCollectionDelete:
		collection := e.value(expression.Collection)
		key := e.value(expression.Key)
		result := e.temporary()
		e.line("bool %s = adamic_weak_map_remove(%s, adamic_weak_key_find(%s));", result, collection, key)
		return result
	case ir.HasOwn:
		return e.snapshot(ir.Boolean, fmt.Sprintf("adamic_object_has(%s, %s)", e.value(expression.Object), e.value(expression.Key)))
	case ir.ParallelMap:
		return e.parallelMap(expression)
	case ir.ReadTextFile:
		return e.own(ir.Object, fmt.Sprintf("adamic_read_text_file(%s)", e.value(expression.Path)))
	case ir.ProgramArguments:
		return e.own(ir.Array, "adamic_program_arguments()")
	case ir.Utf8Length:
		return fmt.Sprintf("adamic_utf8_length(%s)", e.value(expression.Text))
	case ir.Utf8At:
		text := e.value(expression.Text)
		return e.snapshot(ir.Number, fmt.Sprintf("adamic_utf8_at(%s, %s)", text, e.value(expression.Index)))
	case ir.ReadDirectory:
		return e.own(ir.Object, fmt.Sprintf("adamic_read_directory(%s)", e.value(expression.Path)))
	case ir.FileStatus:
		return e.own(ir.Object, fmt.Sprintf("adamic_file_status(%s)", e.value(expression.Path)))
	case ir.WriteTextFile:
		path := e.value(expression.Path)
		text := e.value(expression.Text)
		return e.own(ir.Object, fmt.Sprintf("adamic_write_text_file(%s, %s)", path, text))
	case ir.ArrayPush:
		array := e.value(expression.Array)
		value := e.value(expression.Value)
		if expression.Element.IsReference() {
			value = e.heldReferenceIn(array, value)
		}
		// The append happens here, in JavaScript's order, and the new length is the value.
		e.line("adamic_array_push(%s, (adamic_value){.%s = %s});", array, member(expression.Element), slotted(expression.Element, value))
		length := e.temporary()
		e.line("double %s = (double)%s->length;", length, array)
		return length
	case ir.ArrayJoin:
		if expression.Depth > 0 {
			return e.libraryArrayJoin(expression)
		}
		array := e.value(expression.Array)
		separator := e.value(expression.Separator)
		result := e.own(ir.String, fmt.Sprintf("adamic_array_join(%s, %s, %s)", array, separator, joinKind(expression.Element)))
		// Past V8's longest, a RangeError is pending and the result empty, let go with the rest.
		e.checkThrown()
		return result
	case ir.ArrayLiteral:
		if len(expression.Metadata) != 0 {
			return e.nodeArrayLiteral(expression)
		}
		if array, ok := e.constantRecords(expression); ok {
			return array
		}
		if spread, ok := e.spreadArray(expression); ok {
			return spread
		}
		if expression.Spread != nil {
			// A spread is iterated where it stands, before the elements after it are evaluated, so the
			// array is made first (which nothing can see) and each element appended as it comes.
			array := e.own(ir.Array, fmt.Sprintf("adamic_array_make(0, %s)", arrayElement(expression.Element)))
			e.adoptGraph(array, "sizeof *"+array, e.graphTypes(expression.GraphTypes) && !expression.ProgramRegion)
			e.adoptProgram(array, "sizeof *"+array, expression.ProgramRegion)
			for index, element := range expression.Elements {
				value := e.value(element)
				switch {
				case expression.Spread[index]:
					e.line("adamic_array_append(%s, %s);", array, value)
				case expression.Element.IsReference():
					e.line("adamic_array_push(%s, (adamic_value){.reference = %s});", array, e.heldReferenceIn(array, value))
				default:
					e.line("adamic_array_push(%s, (adamic_value){.%s = %s});", array, member(expression.Element), slotted(expression.Element, value))
				}
			}
			return array
		}
		if array, constant := e.constantArray(expression); constant {
			return array
		}
		elements := make([]string, 0, len(expression.Elements))
		for _, element := range expression.Elements {
			elements = append(elements, e.value(element))
		}
		array := e.own(ir.Array, fmt.Sprintf("adamic_array_make(%d, %s)", len(elements), arrayElement(expression.Element)))
		e.adoptGraph(array, "sizeof *"+array, e.graphTypes(expression.GraphTypes) && !expression.ProgramRegion)
		e.adoptProgram(array, "sizeof *"+array, expression.ProgramRegion)
		for _, element := range elements {
			if expression.Element.IsReference() {
				element = e.heldReferenceIn(array, element)
			}
			e.line("adamic_array_push(%s, (adamic_value){.%s = %s});", array, member(expression.Element), slotted(expression.Element, element))
		}
		return array
	case ir.FunctionLength:
		// Read the Adamic closure's runtime source arity, not its adapter's parameters.
		value := e.value(expression.Function)
		if expression.Optional {
			return e.snapshot(ir.MaybeNumber, fmt.Sprintf("(%s == NULL ? %s : (adamic_maybe_number){true, (double)%s->source_length})", value, zero(ir.MaybeNumber), value))
		}
		return e.snapshot(ir.Number, fmt.Sprintf("(double)%s->source_length", value))
	case ir.Length:
		if expression.Array.Type().IsTypedArray() {
			array := e.value(expression.Array)
			length := fmt.Sprintf("adamic_typed_array_length(%s)", array)
			if expression.Optional {
				return e.snapshot(ir.MaybeNumber, fmt.Sprintf("(%s == NULL ? %s : (adamic_maybe_number){true, %s})", array, zero(ir.MaybeNumber), length))
			}
			return e.snapshot(ir.Number, length)
		}
		if expression.Optional {
			array := e.value(expression.Array)
			return e.snapshot(ir.MaybeNumber, fmt.Sprintf("(%s == NULL ? %s : (adamic_maybe_number){true, (double)%s->length})", array, zero(ir.MaybeNumber), array))
		}
		return e.snapshot(ir.Number, fmt.Sprintf("(double)%s->length", e.value(expression.Array)))
	case ir.JSONEncode:
		return e.jsonEncode(expression)
	case ir.JSONDecode:
		return e.jsonDecode(expression)
	case ir.JSONStringify:
		return e.jsonStringify(expression)
	case ir.JSONNull:
		return "NULL"
	case ir.MathCall:
		return e.mathCall(expression)
	case ir.StringFromCodes:
		function := "adamic_string_from_char_codes"
		if expression.CodePoints {
			function = "adamic_string_from_code_points"
		}
		var result string
		if expression.Spread != nil {
			result = e.own(ir.String, fmt.Sprintf("%s_of(%s)", function, e.value(expression.Spread)))
		} else {
			codes := make([]string, 0, len(expression.Codes))
			for _, code := range expression.Codes {
				codes = append(codes, e.value(code))
			}
			if len(codes) == 0 {
				result = e.own(ir.String, function+"(0, NULL)")
			} else {
				result = e.own(ir.String, fmt.Sprintf("%s(%d, (const double[]){%s})", function, len(codes), strings.Join(codes, ", ")))
			}
		}
		// A code point out of range leaves a RangeError pending, and an empty result, let go with the
		// rest (from_codes.c).
		if expression.MayThrow() {
			e.checkThrown()
		}
		return result
	case ir.RecordCoalesce:
		return e.recordCoalesce(expression)
	case ir.RecordCall:
		return e.recordCall(expression)
	case ir.RecordLiteral:
		return e.dictionaryLiteral(expression)
	case ir.ObjectCall:
		return e.objectCall(expression)
	case ir.NumberCall:
		if expression.Function == "toBoolean" && len(expression.Arguments) == 1 {
			if present, ok := e.optionalFunctionPresence(expression.Arguments[0]); ok {
				return present
			}
		}
		if value, known := e.libraryNumberCall(expression); known {
			return value
		}
		arguments := []string{}
		for _, argument := range expression.Arguments {
			arguments = append(arguments, e.value(argument))
		}
		switch expression.Function {
		case "parseInt":
			// A radix left out is undefined, which ToInt32 makes 0: detect it from the text.
			radix := "0.0"
			if len(arguments) == 2 {
				radix = arguments[1]
			}
			return e.snapshot(ir.Number, fmt.Sprintf("adamic_number_parse_int(%s, %s)", arguments[0], radix))
		case "parseFloat":
			return e.snapshot(ir.Number, fmt.Sprintf("adamic_number_parse_float(%s)", arguments[0]))
		case "isNaN":
			return fmt.Sprintf("isnan(%s)", arguments[0])
		case "isFinite":
			return fmt.Sprintf("isfinite(%s)", arguments[0])
		case "isInteger":
			return fmt.Sprintf("(isfinite(%s) && trunc(%s) == %s)", arguments[0], arguments[0], arguments[0])
		}
		return fmt.Sprintf("(isfinite(%s) && trunc(%s) == %s && fabs(%s) <= 9007199254740991.0)", arguments[0], arguments[0], arguments[0], arguments[0])
	case ir.ToFixed:
		value := e.value(expression.Value)
		digits := e.value(expression.Digits)
		result := e.own(ir.String, fmt.Sprintf("adamic_number_to_fixed(%s, %s)", value, digits))
		// Digits out of range leave a RangeError pending, and an empty result, let go with the rest.
		if expression.MayThrow() {
			e.checkThrown()
		}
		return result
	case ir.NumberFormat:
		return e.numberFormat(expression)
	}
	if use, isUse := expression.(ir.PlaceholderUse); isUse {
		name := "?"
		if e.functionIndex >= 0 && e.functionIndex < len(e.program.Functions) {
			name = e.program.Functions[e.functionIndex].Name
		}
		panic(fmt.Sprintf("native: no C for ir.PlaceholderUse W16 function=%d name=%s origin=%q use=%q path=%q where=%q of=%v value=%T", e.functionIndex, name, use.Origin, use.Use, use.Path, use.Where, use.Of, use.Value))
	}
	panic(fmt.Sprintf("native: no C for %T", expression))
}

// cBitwise are the runtime's bitwise operators (bitwise.c).
var cBitwise = map[ir.Operator]string{
	ir.BitAnd: "adamic_bitwise_and", ir.BitOr: "adamic_bitwise_or", ir.BitXor: "adamic_bitwise_xor",
	ir.ShiftLeft: "adamic_shift_left", ir.ShiftRight: "adamic_shift_right", ir.ShiftRightUnsigned: "adamic_shift_right_unsigned",
}

var cOperators = map[ir.Operator]string{
	ir.Add: "+", ir.Subtract: "-", ir.Multiply: "*", ir.Divide: "/",
	ir.Less: "<", ir.LessOrEqual: "<=", ir.Greater: ">", ir.GreaterOrEqual: ">=",
	ir.Equal: "==", ir.NotEqual: "!=",
}

func (e *emitter) binary(operator ir.Operator, operandType ir.Type, left string, right string) string {
	switch {
	case operator == ir.Remainder:
		// JavaScript's % is C's fmod: truncated, with the sign of the dividend.
		return fmt.Sprintf("fmod(%s, %s)", left, right)
	case operator == ir.Power:
		return fmt.Sprintf("adamic_power(%s, %s)", left, right)
	case cBitwise[operator] != "":
		return fmt.Sprintf("%s(%s, %s)", cBitwise[operator], left, right)
	case operandType == ir.String && (operator == ir.Less || operator == ir.LessOrEqual || operator == ir.Greater || operator == ir.GreaterOrEqual):
		return fmt.Sprintf("(adamic_string_compare(%s, %s) %s 0)", left, right, cOperators[operator])
	case operandType == ir.String && operator == ir.Equal:
		return fmt.Sprintf("adamic_string_equal(%s, %s)", left, right)
	case operandType == ir.String && operator == ir.NotEqual:
		return fmt.Sprintf("(!adamic_string_equal(%s, %s))", left, right)
	case operandType.IsMaybe() && (operator == ir.Equal || operator == ir.NotEqual):
		return pairEquality(operator, operandType, left, right)
	case operandType == ir.Union && operator == ir.Equal:
		return fmt.Sprintf("adamic_union_equal(%s, %s)", left, right)
	case operandType == ir.Union && operator == ir.NotEqual:
		return fmt.Sprintf("(!adamic_union_equal(%s, %s))", left, right)
	}
	if operator == ir.Equal || operator == ir.NotEqual {
		return e.scalarEquality(operator, operandType, left, right)
	}
	return fmt.Sprintf("(%s %s %s)", left, cOperators[operator], right)
}

// narrowedAwayMessage is the panic of a number or a boolean the checker narrowed undefined out of,
// read where a call since put it back (ir.Unwrap). JavaScript would go on computing with undefined.
const narrowedAwayMessage = "undefined where the checker narrowed it away: a call since the narrowing put it back"

func (e *emitter) makeClosure(expression ir.MakeClosure, bound bool, graphTypes []int) string {
	target := e.program.Functions[expression.Function]
	environment := target.Environment
	if !bound && target.NestedParent > 0 {
		identity := e.program.Functions[target.NestedParent-1].FrameIdentity
		if identity > 0 {
			cells := make([]string, 0, len(environment))
			for _, local := range environment {
				cells = append(cells, e.cellReference(local))
			}
			constructor := "adamic_closure_canonical"
			if e.program.PackedCountNeeded(expression.Function) {
				constructor = "adamic_counted_closure_canonical"
			}
			if target.GraphClosure {
				constructor += "_graph"
			}
			discard := ""
			if e.closureDiscards {
				// Stored once, where the closure is made, not on each return of the cached one.
				discard = ", " + e.discardOf(expression.Function)
			}
			closure := e.own(ir.Closure, fmt.Sprintf("%s(%s, %s, %d, (adamic_cell *const[]){%s}%s)", constructor, e.cellReference(identity-1), e.functionName(expression.Function), len(environment), strings.Join(cells, ", "), discard))
			e.line("%s->source_length = %d;", closure, target.SourceLength)
			return closure
		}
	}
	constructor := "adamic_closure_new"
	if bound {
		constructor = "adamic_bound_closure_new"
	}
	if e.program.PackedCountNeeded(expression.Function) {
		constructor = "adamic_counted_closure_new"
		if bound {
			constructor = "adamic_counted_bound_closure_new"
		}
	}
	closure := e.own(ir.Closure, fmt.Sprintf("%s(%s, %d)", constructor, e.functionName(expression.Function), len(environment)))
	e.line("%s->source_length = %d;", closure, target.SourceLength)
	if e.program.Functions[expression.Function].Receiver {
		e.line("%s->receiver = true;", closure)
	}
	e.closureDiscard(closure, expression.Function)
	e.adoptGraph(closure, fmt.Sprintf("sizeof *%s + %d * sizeof(adamic_cell *)", closure, len(environment)), (target.GraphClosure || e.graphTypes(graphTypes)) && !expression.ProgramRegion && !target.ProgramRegion)
	e.adoptProgram(closure, fmt.Sprintf("sizeof *%s + %d * sizeof %s->cells[0]", closure, len(environment), closure), expression.ProgramRegion || target.ProgramRegion)
	for index, local := range environment {
		e.line("%s->cells[%d] = %s;", closure, index, e.heldReferenceIn(closure, e.cellReference(local)))
	}
	return closure
}

// bindAbsentMessage is what Node throws for value.weigh.bind(value) where value holds no weigh, measured on
// Node 24.19 (#8vptg16, J-0rft329): a TypeError, which checkDefinedWhen throws for the prefix.
const bindAbsentMessage = "TypeError: Cannot read properties of undefined (reading 'bind')"

// Lookup precedes every fixed argument. The own closure is held independently
// of the object, so replacing its field cannot retarget an existing binding.
func (e *emitter) boundMethod(expression ir.BoundMethod) string {
	object := e.snapshot(ir.Object, e.value(expression.Object))
	method := e.temporary()
	if e.program.ClosureConventionNeeded() {
		e.line("adamic_method_entry %s = {0};", method)
	} else {
		e.line("adamic_method_entry %s = NULL;", method)
	}
	target := e.own(ir.Closure, fmt.Sprintf("adamic_retain(adamic_object_callee(%s, %s, &%s, &%s))", object, cString(expression.Name), e.cache(), method))
	if expression.Optional {
		// A nullable union distinguishes null from undefined with the shared sentinel.
		e.line("if ((adamic_heap *)%s == &adamic_null) { adamic_release(%s); %s = NULL; }", target, target, target)
	}
	makeValue := func() string {
		arguments := []string{target, object}
		for _, fixed := range expression.Fixed {
			arguments = append(arguments, e.value(fixed))
		}
		result := e.own(ir.Closure, fmt.Sprintf("%s(%s)", e.functionName(expression.Factory), strings.Join(arguments, ", ")))
		e.line("if (%s != NULL) %s->source_length = %s->source_length > %d ? %s->source_length - %d : 0;", target, result, target, len(expression.Fixed), target, len(expression.Fixed))
		if e.program.ClosureConventionNeeded() {
			e.line("%s->bound_method_storage.counted = %s.counted;", result, method)
			e.line("if (%s.counted) {", method)
			e.line("%s->bound_method_storage.counted_code = %s.counted_code;", result, method)
			e.line("} else {")
			e.line("%s->bound_method_storage.code = %s.code;", result, method)
			e.line("}")
		} else {
			e.line("%s->bound_method_storage.counted = false;", result)
			e.line("%s->bound_method_storage.code = %s;", result, method)
		}
		return result
	}
	if !expression.Optional {
		// A non-optional bind of a method the receiver doesn't hold, such as a spread's copy seen as a type
		// declaring one, found nothing: no closure and no method code. It throws here, before any fixed
		// argument runs, what Node throws reading bind off undefined, a TypeError a catch takes (#8vptg16),
		// rather than leave the bound closure a null code pointer to call (#1k4z29h). Lowering and the flow
		// graph count it as a throw (ir.BoundMethod's Throws).
		e.checkDefinedWhen(fmt.Sprintf("%s == NULL && !(%s)", target, e.methodPresent(method)), bindAbsentMessage)
		return makeValue()
	}
	text, value, owned := e.asideWith(makeValue)
	result := e.temporary()
	e.line("adamic_closure *%s = NULL;", result)
	present := e.methodPresent(method)
	e.line("if (%s != NULL || %s) {", target, present)
	e.out.WriteString(text)
	e.line("%s = %s;", result, retained(value))
	for index := len(owned) - 1; index >= 0; index-- {
		e.line("adamic_release(%s);", owned[index])
	}
	e.line("}")
	e.owned = append(e.owned, result)
	return result
}
