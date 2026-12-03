// Functions and declarations moved unchanged from emit.go.
package native

import (
	"fmt"
	"github.com/system-inc/adamic/internal/flow"
	"github.com/system-inc/adamic/internal/ir"
	"strconv"
	"strings"
)

// narrowedAwayMessage is the panic of a number or a boolean the checker narrowed undefined out of,
// read where a call since put it back (ir.Unwrap). JavaScript would go on computing with undefined.
const narrowedAwayMessage = "undefined where the checker narrowed it away: a call since the narrowing put it back"

// value emits what an expression needs evaluated first, in JavaScript's order, and returns a C
// expression that stays valid to the end of the statement.
func (nativeEmitter *emitter) evaluate(expression ir.Expression) string {
	switch expression := expression.(type) {
	case ir.ViewElement:
		return nativeEmitter.viewElement(expression)
	case ir.TypedArrayNew, ir.TypedArrayFill, ir.TypedArraySet, ir.TypedArraySubarray, ir.TypedArraySort:
		return nativeEmitter.typedArrayValue(expression)
	case ir.HasProperty:
		value := nativeEmitter.value(expression.Object)
		return nativeEmitter.snapshot(
			ir.Boolean,
			fmt.Sprintf("adamic_has_property(%s, %s)", value, cString(expression.Name)),
		)
	case ir.DynamicProperty:
		value := nativeEmitter.value(expression.Object)
		return nativeEmitter.own(
			ir.Union,
			fmt.Sprintf("adamic_dynamic_property(%s, %s)", value, cString(expression.Name)),
		)
	case ir.DynamicKeyedProperty:
		// The object, then the key, as Reflect.get's arguments are evaluated; both are borrowed for
		// the call, and the union it gives is owned (a getter's result, a retained slot or record value,
		// or a new box).
		value := nativeEmitter.value(expression.Object)
		key := nativeEmitter.value(expression.Key)
		classes := "NULL, 0"
		if rows := nativeEmitter.keyedClassRows(); len(rows) > 0 {
			classes = fmt.Sprintf("adamic_keyed_classes, %d", len(rows))
		}
		result := nativeEmitter.own(
			ir.Union,
			fmt.Sprintf("adamic_dynamic_property_keyed(%s, %s, %s)", value, key, classes),
		)
		var statement ir.Statement = ir.Evaluate{Value: expression}
		if flow.CanThrow(nativeEmitter.program, &flow.Instruction{At: &statement, Expression: expression}) {
			nativeEmitter.checkThrown()
		}
		return result
	case ir.ProcessCall:
		return nativeEmitter.processCall(expression)
	case ir.NodeHostCall:
		return nativeEmitter.nodeHostCall(expression)
	case ir.NodeFSFile:
		return nativeEmitter.nodeFSFile(expression)
	case ir.NodeBufferCall:
		return nativeEmitter.nodeBufferCall(expression)
	case ir.PromiseValue:
		return nativeEmitter.promiseValue(expression)
	case ir.Await:
		// Invariant: normalization moves every await into a Declare or an Evaluate of its own, and the async emitter
		// (async_ordinary.go) emits only its operand, so no await reaches an expression.
		panic("native: await was not exposed before state cutting")
	case ir.Yield:
		// Invariant: a yield appears only as an Evaluate of its own (ir.Yield), whose operand alone the state emitter
		// (async_ordinary.go) emits, so no yield reaches an expression.
		panic("native: yield was not exposed before state cutting")
	case ir.GeneratorNext:
		return nativeEmitter.generatorNext(expression)
	case ir.IteratorNext:
		return nativeEmitter.iteratorNext(expression)
	case ir.GeneratorDone:
		return nativeEmitter.snapshot(ir.Boolean, fmt.Sprintf(
			"adamic_generator_done(%s)",
			generatorPointer(expression.Generator, nativeEmitter.value(expression.Generator)),
		))
	case ir.IterableOf:
		// The generator itself, or the Map, Set or array (#8vcnjma), seen as the object an Iterable<T>
		// slot holds: no retain, no release.
		// A stored generator's one read moves the frame out of its local into the statement's
		// temporary, let go of after the call, or by a later argument's throw before it (#qk8rztp
		// S2c-4-1).
		if read, isMove := generatorMove(expression.Value); isMove {
			return fmt.Sprintf("((adamic_object *)%s)", nativeEmitter.moveOut(expression.Value, read))
		}
		return fmt.Sprintf("((adamic_object *)%s)", nativeEmitter.value(expression.Value))
	case ir.IsGenerator:
		return nativeEmitter.snapshot(
			ir.Boolean,
			fmt.Sprintf("adamic_generator_is(%s)", nativeEmitter.value(expression.Value)),
		)
	case ir.IsCollectionIterator:
		return nativeEmitter.snapshot(
			ir.Boolean,
			fmt.Sprintf("adamic_collection_iterator_is(%s)", nativeEmitter.value(expression.Value)),
		)
	case ir.IsMapOrSet:
		return nativeEmitter.snapshot(
			ir.Boolean,
			fmt.Sprintf("adamic_map_is(%s)", nativeEmitter.value(expression.Value)),
		)
	case ir.IsRegExpGroups:
		return nativeEmitter.snapshot(
			ir.Boolean,
			fmt.Sprintf("adamic_regexp_groups_is(%s)", nativeEmitter.value(expression.Value)),
		)
	case ir.ObjectTag:
		// An immortal literal, so it's neither owned nor released, as BooleanToString's isn't.
		return nativeEmitter.snapshot(
			ir.String,
			fmt.Sprintf("adamic_object_to_string((const void *)(%s))", nativeEmitter.value(expression.Value)),
		)
	case ir.RegExpNew:
		for _, argument := range expression.Arguments {
			nativeEmitter.value(argument)
		}
		return nativeEmitter.own(ir.Object, fmt.Sprintf(
			"adamic_regex_new(&%s, &%s, &%s)",
			nativeEmitter.regexName(expression.Index),
			stringName(nativeEmitter.program.Strings[expression.Source]),
			stringName(nativeEmitter.program.Strings[expression.Flags]),
		))
	case ir.RegExpCall:
		return nativeEmitter.regexCall(expression)
	case ir.RegExpGroup:
		object := nativeEmitter.value(expression.Object)
		value := fmt.Sprintf(
			"(%s)adamic_regex_group_lookup(%s, %s, %t)",
			cType(expression.Of),
			object,
			cString(expression.Name),
			expression.Optional,
		)
		return nativeEmitter.own(expression.Of, "adamic_retain("+value+")")
	case ir.RegExpProperty:
		return nativeEmitter.regexProperty(expression)
	case ir.Null:
		return "NULL"
	case ir.IsNull:
		// A present/value pair represents a scalar or undefined.
		if expression.AlwaysFalse || expression.Value.Type().IsMaybe() {
			nativeEmitter.value(expression.Value)
			return "false"
		}
		if expression.Value.Type() == ir.Union {
			return fmt.Sprintf("(%s == &adamic_null)", nativeEmitter.value(expression.Value))
		}
		return fmt.Sprintf("(%s == NULL)", nativeEmitter.value(expression.Value))
	case ir.NumberConstant:
		return cNumber(expression.Value)
	case ir.BooleanConstant:
		return strconv.FormatBool(expression.Value)
	case ir.StringConstant:
		return "&" + stringName(nativeEmitter.program.Strings[expression.Index])
	case ir.Read:
		return nativeEmitter.read(expression)
	case ir.Truthy:
		if present, ok := nativeEmitter.optionalFunctionPresence(expression.Value); ok {
			return present
		}
		return nativeEmitter.toBoolean(expression.Value.Type(), nativeEmitter.value(expression.Value))
	case ir.Void:
		nativeEmitter.line("(void)%s;", nativeEmitter.value(expression.Value))
		if expression.Type().IsMaybe() {
			return zero(expression.Type())
		}
		return "NULL"
	case ir.Comma:
		nativeEmitter.line("(void)%s;", nativeEmitter.value(expression.Left))
		return nativeEmitter.value(expression.Right)
	case ir.Effects:
		return nativeEmitter.effects(expression)
	case ir.LogicalAssignment:
		return nativeEmitter.logicalAssignment(expression)
	case ir.Logical:
		return nativeEmitter.logicalValue(expression)
	case ir.Unary:
		operand := nativeEmitter.value(expression.Operand)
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
			return nativeEmitter.logical(expression)
		}
		return nativeEmitter.binary(
			expression.Operator,
			expression.Left.Type(),
			nativeEmitter.value(expression.Left),
			nativeEmitter.value(expression.Right),
		)
	case ir.Call:
		if expression.Accessor != "" {
			result := nativeEmitter.accessorCall(expression)
			if nativeEmitter.program.CallMayThrow(expression) {
				nativeEmitter.checkThrown()
			}
			return result
		}
		region := nativeEmitter.regionFor(expression)
		arguments := nativeEmitter.arguments(expression)
		call := nativeEmitter.callCode(expression, arguments)
		var result string
		switch {
		case region != "":
			// What it returns is in that region: no count to own (region.go).
			result = nativeEmitter.regionValue(fmt.Sprintf(
				"%s(%s)",
				nativeEmitter.regionFunctionName(expression.Function),
				strings.Join(append([]string{region}, arguments...), ", "),
			))
		case expression.Returns.IsReference():
			result = nativeEmitter.own(expression.Returns, call)
		default:
			result = nativeEmitter.temporary()
			nativeEmitter.line("%s %s = %s;", cType(expression.Returns), result, call)
		}
		if nativeEmitter.program.CallMayThrow(expression) {
			// A throw left the call: the result is the zero value it returned, owned like any.
			nativeEmitter.checkThrown()
		}
		return result
	case ir.HasAccessor:
		return nativeEmitter.snapshot(ir.Boolean, fmt.Sprintf(
			"adamic_accessor_find(%s, %s) != NULL",
			nativeEmitter.value(expression.Object),
			cString(expression.Name),
		))
	case ir.InstanceOf:
		value := nativeEmitter.value(expression.Value)
		if !expression.Value.Type().IsReference() {
			nativeEmitter.line("(void)%s;", value)
			return nativeEmitter.snapshot(ir.Boolean, "false")
		}
		if expression.Exact {
			return nativeEmitter.snapshot(ir.Boolean, fmt.Sprintf(
				"(%s != NULL && ((adamic_object *)%s)->class == &%s)",
				value,
				value,
				nativeEmitter.className(expression.Class),
			))
		}
		return nativeEmitter.snapshot(
			ir.Boolean,
			fmt.Sprintf("adamic_instanceof(%s, &%s)", value, nativeEmitter.className(expression.Class)),
		)
	case ir.NumberToString:
		return nativeEmitter.own(
			ir.String,
			fmt.Sprintf("adamic_string_from_number(%s)", nativeEmitter.value(expression.Value)),
		)
	case ir.BooleanToString:
		return fmt.Sprintf("((%s) ? &adamic_string_true : &adamic_string_false)", nativeEmitter.value(expression.Value))
	case ir.Concat:
		parts := make([]string, 0, len(expression.Parts))
		for _, part := range expression.Parts {
			parts = append(parts, nativeEmitter.value(part))
		}
		result := nativeEmitter.own(ir.String, fmt.Sprintf(
			"adamic_string_concat(%d, (adamic_string *const[]){%s})",
			len(parts),
			strings.Join(parts, ", "),
		))
		// Past V8's longest, a RangeError is pending and the result empty, let go with the rest.
		if ir.StringLengthMayThrow(expression) {
			nativeEmitter.checkThrown()
		}
		return result
	case ir.Conditional:
		return nativeEmitter.conditional(expression)
	case ir.ObjectLiteral:
		return nativeEmitter.objectLiteral(expression)
	case ir.PhantomMember:
		return nativeEmitter.phantomMember(expression)
	case ir.Property:
		if expression.MethodTruthiness || expression.SlotDefined {
			object := nativeEmitter.snapshot(ir.Object, nativeEmitter.value(expression.Object))
			test := "adamic_object_method_truthy"
			if expression.SlotDefined {
				test = "adamic_object_slot_defined"
			}
			read := fmt.Sprintf("%s(%s, %s, &%s)", test, object, cString(expression.Name), nativeEmitter.cache())
			if expression.Optional {
				read = fmt.Sprintf("(%s != NULL && (adamic_heap *)%s != &adamic_null && %s)", object, object, read)
			}
			return nativeEmitter.snapshot(ir.Boolean, read)
		}
		if expression.Object.Type() == ir.Array {
			return nativeEmitter.nodeArrayProperty(expression)
		}
		if expression.View != "" {
			return nativeEmitter.viewField(expression)
		}
		if expression.Readiness == "" {
			if taken, ok := nativeEmitter.take(expression); ok {
				return taken
			}
		}
		lent := nativeEmitter.lendable && lendable(expression.Of) && !expression.Optional
		object := nativeEmitter.value(expression.Object)
		// Only a read that loads through the slot takes readFieldSlot's guard and the field cache its miss
		// needs. A readiness, maybe or absent read goes by its own road below and the slot is discarded, so
		// it's fieldSlot's, whose bare uniform slot declares no cache.
		var slot string
		if expression.Readiness == "" && !expression.Of.IsMaybe() && !expression.Absent {
			slot = nativeEmitter.readFieldSlot(object, expression.Name, expression.Class)
		} else {
			slot = nativeEmitter.fieldSlot(object, expression.Name, expression.Class)
		}
		if expression.Readiness != "" {
			slot = fmt.Sprintf(
				"adamic_object_read(%s, %s, &%s, %s)",
				object,
				cString(expression.Name),
				nativeEmitter.cache(),
				cString(expression.Readiness),
			)
			if expression.Optional {
				slot = fmt.Sprintf("(%s == NULL ? NULL : %s)", object, slot)
			}
		}
		field := unslotted(expression.Of, fmt.Sprintf("%s->%s", slot, member(expression.Of)))
		if expression.Of.IsMaybe() {
			if expression.Readiness != "" && !expression.Absent {
				nativeEmitter.line("(void)%s;", slot)
			}
			field = fmt.Sprintf(
				"adamic_object_maybe_number(%s, %s, &%s)",
				object,
				cString(expression.Name),
				nativeEmitter.cache(),
			)
			if expression.Of == ir.MaybeBoolean {
				field = fmt.Sprintf(
					"adamic_object_maybe_boolean(%s, %s, &%s)",
					object,
					cString(expression.Name),
					nativeEmitter.cache(),
				)
			}
		}
		if expression.Absent {
			slot := nativeEmitter.temporary()
			lookup := fmt.Sprintf(
				"adamic_object_optional_field(%s, %s, &%s)",
				object,
				cString(expression.Name),
				nativeEmitter.cache(),
			)
			if expression.Optional {
				lookup = fmt.Sprintf("(%s == NULL ? NULL : %s)", object, lookup)
			}
			nativeEmitter.line("adamic_value *%s = %s;", slot, lookup)
			if expression.Readiness != "" {
				nativeEmitter.line("if (%s != NULL) {", slot)
				nativeEmitter.line(
					"\t(void)adamic_object_read(%s, %s, &%s, %s);",
					object,
					cString(expression.Name),
					nativeEmitter.cache(),
					cString(expression.Readiness),
				)
				nativeEmitter.line("}")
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
			return nativeEmitter.snapshot(
				expression.Of,
				fmt.Sprintf("(%s == NULL ? %s : %s)", object, zero(expression.Of), field),
			)
		}
		if expression.Of.IsReference() {
			// A field holds a reference as void *; read through the type the checker proved.
			field = fmt.Sprintf("((%s)%s)", cType(expression.Of), field)
		}
		if expression.Optional && expression.Type().IsMaybe() {
			return nativeEmitter.snapshot(
				expression.Type(),
				fmt.Sprintf("(%s == NULL ? %s : %s)", object, zero(expression.Type()), maybe(expression.Type(), field)),
			)
		}
		if expression.Optional {
			field = fmt.Sprintf("(%s == NULL ? NULL : %s)", object, field)
		}
		// Read now, when JavaScript reads it: a call later in the statement may write the field. A
		// reference is retained, so that write can't free it from under its reader, unless nothing
		// can run before it's used (borrow.go).
		if lent {
			nativeEmitter.self = true
			return nativeEmitter.snapshot(expression.Of, field)
		}
		if expression.Of.IsReference() {
			return nativeEmitter.own(expression.Of, fmt.Sprintf("adamic_retain(%s)", field))
		}
		return nativeEmitter.snapshot(expression.Of, field)
	case ir.Undefined:
		return "NULL"
	case ir.IsUndefined:
		if present, ok := nativeEmitter.optionalFunctionPresence(expression.Value); ok {
			return "(!" + present + ")"
		}
		if expression.Value.Type().IsMaybe() {
			return fmt.Sprintf("(!(%s).present)", nativeEmitter.value(expression.Value))
		}
		return fmt.Sprintf("(%s == NULL)", nativeEmitter.value(expression.Value))
	case ir.Unwrap:
		if expression.Proven {
			return fmt.Sprintf("(%s).%s", nativeEmitter.value(expression.Value), member(expression.Type()))
		}
		// The checker narrowed undefined away, but a call since may have put it back (ir.Unwrap).
		value := nativeEmitter.snapshot(expression.Value.Type(), nativeEmitter.value(expression.Value))
		nativeEmitter.line("if (!%s.present) {", value)
		nativeEmitter.line("\tstatic const char message[] = %s;", cArray(narrowedAwayMessage))
		nativeEmitter.line("\tadamic_panic(message, sizeof message - 1);")
		nativeEmitter.line("}")
		return fmt.Sprintf("(%s).%s", value, member(expression.Type()))
	case ir.Defined:
		value := nativeEmitter.value(expression.Value)
		nativeEmitter.checkDefined(value, expression.Message)
		return value
	case ir.MaybeOf:
		if expression.Value == nil {
			return zero(expression.Of)
		}
		return maybe(expression.Of, nativeEmitter.value(expression.Value))
	case ir.MaybeToString:
		return nativeEmitter.maybeToString(expression.Value)
	case ir.Box:
		return nativeEmitter.box(expression.Value)
	case ir.MakeError:
		return nativeEmitter.makeError(expression)
	case ir.WeakOf:
		return nativeEmitter.own(ir.Weak, fmt.Sprintf("adamic_weak_of(%s)", nativeEmitter.value(expression.Value)))
	case ir.WeakTarget:
		target := "adamic_weak_target"
		if expression.Present {
			target = "adamic_weak_target_present"
		}
		// Retained, as any reference read out of a slot is: a call later in the statement may let go
		// of the last strong holder.
		return nativeEmitter.own(expression.To, fmt.Sprintf(
			"(%s)adamic_retain(%s(%s))",
			cType(expression.To),
			target,
			nativeEmitter.value(expression.Value),
		))
	case ir.Narrow:
		return nativeEmitter.narrow(expression)
	case ir.ArrayIsArray:
		value := nativeEmitter.snapshot(ir.Union, nativeEmitter.value(expression.Value))
		return fmt.Sprintf("(%s != NULL && %s->kind == adamic_kind_array)", value, value)
	case ir.RecordStorage:
		// A record of numbers or booleans keeps its values unboxed, which a read by key into a union
		// would take for pointers. Only an entries record, whose values are references, is seen
		// through a fixed type (lower's recordStorageView), so another here is a road lowering missed.
		object := nativeEmitter.snapshot(ir.Object, nativeEmitter.value(expression.Value))
		const scalars = "compiler bug: a record of numbers or booleans reached a weak field read"
		nativeEmitter.line(
			"if (adamic_record_is(%s) && adamic_record_values(%s) != adamic_field_reference) adamic_panic(%s, %d);",
			object,
			object,
			cString(scalars),
			len(scalars),
		)
		return fmt.Sprintf("adamic_record_is(%s)", object)
	case ir.TypeOf:
		return nativeEmitter.typeOf(expression)
	case ir.UnionToString:
		return nativeEmitter.own(
			ir.String,
			fmt.Sprintf("adamic_union_to_string(%s)", nativeEmitter.value(expression.Value)),
		)
	case ir.UnknownKind:
		return nativeEmitter.snapshot(
			ir.Number,
			fmt.Sprintf("adamic_union_kind((const adamic_heap *)(%s))", nativeEmitter.value(expression.Value)),
		)
	case ir.OwnFunction:
		return nativeEmitter.snapshot(ir.Boolean, fmt.Sprintf(
			"adamic_object_own_function((const adamic_heap *)(%s), %s)",
			nativeEmitter.value(expression.Object),
			cString(expression.Name),
		))
	case ir.ErrorToString:
		return nativeEmitter.own(
			ir.String,
			fmt.Sprintf("adamic_error_to_string((const adamic_object *)(%s))", nativeEmitter.value(expression.Value)),
		)
	case ir.ArrayOfScalars:
		return nativeEmitter.snapshot(
			ir.Boolean,
			fmt.Sprintf("adamic_array_of_scalars((const adamic_heap *)(%s))", nativeEmitter.value(expression.Array)),
		)
	case ir.JoinEnter:
		return nativeEmitter.snapshot(
			ir.Boolean,
			fmt.Sprintf("adamic_join_enter((const adamic_heap *)(%s))", nativeEmitter.value(expression.Array)),
		)
	case ir.JoinLeave:
		return "adamic_join_leave()"
	case ir.Coalesce:
		return nativeEmitter.coalesce(expression)
	case ir.StringLength:
		if expression.Optional {
			text := nativeEmitter.value(expression.Value)
			return nativeEmitter.snapshot(ir.MaybeNumber, fmt.Sprintf(
				"(%s == NULL ? %s : (adamic_maybe_number){true, adamic_string_length(%s)})",
				text,
				zero(ir.MaybeNumber),
				text,
			))
		}
		return fmt.Sprintf("adamic_string_length(%s)", nativeEmitter.value(expression.Value))
	case ir.CharCodeAt:
		value := nativeEmitter.value(expression.Value)
		index := nativeEmitter.value(expression.Index)
		return fmt.Sprintf("adamic_string_char_code_at(%s, %s)", value, index)
	case ir.ObjectKeys, ir.ClosureSelf, ir.LibraryGlobal:
		return nativeEmitter.libraryLanguageValue(expression)
	case ir.BoundMethod:
		return nativeEmitter.boundMethod(expression)
	case ir.BoundClosure:
		closure := nativeEmitter.makeClosure(
			ir.MakeClosure{Function: expression.Function, ProgramRegion: expression.ProgramRegion},
			true,
			expression.GraphTypes,
		)
		target := nativeEmitter.temporary()
		nativeEmitter.line("const adamic_closure *%s = %s->cells[0]->value.reference;", target, closure)
		// For a class-method entry, the bind factory captures `NULL` in cells[0],
		// with the entry stored separately in bound_method_storage. Other targets
		// are closures from adamic_object_callee or the ordinary function operand.
		// boundLengthMethodEntry refuses observations of entry-backed bindings.
		nativeEmitter.line(
			"if (%s != NULL) %s->source_length = %s->source_length > %d ? %s->source_length - %d : 0;",
			target,
			closure,
			target,
			expression.Fixed,
			target,
			expression.Fixed,
		)
		return closure
	case ir.MakeClosure:
		return nativeEmitter.makeClosure(expression, false, nil)
	case ir.CallClosure:
		property, check, isMethod := ir.MethodCallee(expression.Closure)
		if !isMethod {
			return nativeEmitter.callThrough(expression, nativeEmitter.value(expression.Closure), "")
		}
		if check != nil && property.Optional {
			// Invariant: lower's callClosure keeps a checked o?.m() on the plain road, never a method callee.
			panic("compiler bug: a checked method callee read through ?.")
		}
		// object.name(...) through an interface, checked or not (ir.MethodCallee). The object stays
		// alive for the call though an argument may write where it was read from: a call lends nothing
		// (borrow.go), so a read of a global, a captured variable, a field or an element is retained
		// when it's read, and a local can't be written in the middle of an expression.
		receiver := nativeEmitter.value(property.Object)
		if !property.Optional {
			return nativeEmitter.callThrough(expression, "", receiver)
		}
		// object?.name(...): undefined, the method not looked up and the arguments not evaluated,
		// where the object is undefined, as JavaScript's chain stops there. object?.name?.(...) is this
		// around callThrough's optional call (optionalCallThrough); null is `NULL` in an object's slot too.
		text, value, owned := nativeEmitter.asideWith(
			func() string { return nativeEmitter.callThrough(expression, "", receiver) },
		)
		result := "0"
		if expression.Returns != 0 {
			// Undefined: `NULL` for a reference, which zero isn't for a string.
			undefined := "NULL"
			if !expression.Returns.IsReference() {
				undefined = zero(expression.Returns)
			}
			result = nativeEmitter.temporary()
			nativeEmitter.line("%s %s = %s;", cType(expression.Returns), result, undefined)
		}
		nativeEmitter.line("if (%s != NULL) {", receiver)
		nativeEmitter.out.WriteString(text)
		nativeEmitter.indent++
		switch {
		case expression.Returns == 0:
		case expression.Returns.IsReference():
			nativeEmitter.line("%s = %s;", result, retained(value))
		default:
			nativeEmitter.line("%s = %s;", result, value)
		}
		for index := len(owned) - 1; index >= 0; index-- {
			nativeEmitter.line("adamic_release(%s);", owned[index])
		}
		nativeEmitter.indent--
		nativeEmitter.line("}")
		if expression.Returns.IsReference() {
			nativeEmitter.owned = append(nativeEmitter.owned, result)
		}
		return result
	case ir.ArrayMap:
		if expression.ElementCheck == nil {
			if mapped, ok := nativeEmitter.mapped(expression); ok {
				return mapped
			}
		}
		source := nativeEmitter.temporary()
		nativeEmitter.line("adamic_array *%s = %s;", source, nativeEmitter.value(expression.Array))
		callback := nativeEmitter.value(expression.Callback)
		mapped := nativeEmitter.own(
			ir.Array,
			fmt.Sprintf("adamic_array_make(%s->length, %s)", source, arrayElement(expression.Result)),
		)
		nativeEmitter.adoptGraph(
			mapped,
			"sizeof *"+mapped,
			nativeEmitter.graphTypes(expression.GraphTypes) && !expression.ProgramRegion,
		)
		nativeEmitter.adoptProgram(mapped, "sizeof *"+mapped, expression.ProgramRegion)
		count, index := nativeEmitter.temporary(), nativeEmitter.temporary()
		// The length is read once, as JavaScript's map does; an array the callback shrinks is a
		// panic here rather than JavaScript's holes, which 0.1 has no way to hold.
		nativeEmitter.line("size_t %s = %s->length;", count, source)
		nativeEmitter.line("for (size_t %s = 0; %s < %s; %s++) {", index, index, count, index)
		nativeEmitter.line("\tif (%s >= %s->length) {", index, source)
		nativeEmitter.line("\t\tstatic const char message[] = \"map: the array shrank while it was being mapped\";")
		nativeEmitter.line("\t\tadamic_panic(message, sizeof message - 1);")
		nativeEmitter.line("\t}")
		nativeEmitter.iteration(func(func()) {
			element := nativeEmitter.temporary()
			input := fmt.Sprintf("%s->elements[%s]", source, index)
			checked := ""
			if expression.ElementCheck != nil {
				checked = nativeEmitter.temporary()
				nativeEmitter.line(
					"adamic_value %s = %s.payload;",
					checked,
					nativeEmitter.checkedElement(expression.ElementCheck, source, index, false, expression.Element),
				)
				input = checked
			}
			call := nativeEmitter.callbackCall(
				callback,
				expression.Callback,
				expression.CallbackType,
				[]ir.Type{expression.Element, ir.Number, ir.Array},
				input,
				fmt.Sprintf("{.number = (double)%s}", index),
				fmt.Sprintf("{.reference = %s}", source),
			)
			nativeEmitter.line("adamic_value %s = %s;", element, call)
			if checked != "" && expression.Element.IsReference() {
				nativeEmitter.line("adamic_release(%s.reference);", checked)
			}
			// What's mapped so far is the statement's, let go with its temporaries.
			nativeEmitter.closureThrown()
			if nativeEmitter.graphTypes(expression.GraphTypes) && expression.Result.IsReference() {
				nativeEmitter.line("%s.reference = adamic_graph_take(%s, %s.reference);", element, mapped, element)
			}
			// The callback's result comes back owned, and the array takes it as it is: it was never
			// the iteration's.
			nativeEmitter.line("adamic_array_push(%s, %s);", mapped, element)
		})
		nativeEmitter.line("}")
		return mapped
	case ir.ArrayVisit:
		return nativeEmitter.arrayVisit(expression)
	case ir.ArrayReduce:
		return nativeEmitter.arrayReduce(expression)
	case ir.ArraySearch:
		return nativeEmitter.libraryArraySearch(expression)
	case ir.ArrayFill:
		if expression.Array == nil {
			length := nativeEmitter.value(expression.Length)
			value := nativeEmitter.value(expression.Value)
			filled := fmt.Sprintf(
				"adamic_array_filled(%s, %s, %s)",
				length,
				borrowed(expression.Element, value),
				arrayElement(expression.Element),
			)
			if expression.MayThrow() {
				// A length out of range leaves a RangeError pending and makes no array, tested before
				// there's one to own.
				made := nativeEmitter.temporary()
				nativeEmitter.line("adamic_array *%s = %s;", made, filled)
				nativeEmitter.checkThrown()
				filled = made
			}
			return nativeEmitter.programArray(
				nativeEmitter.graphArray(filled, expression.GraphTypes, expression.ProgramRegion),
				expression.ProgramRegion,
			)
		}
		array := nativeEmitter.value(expression.Array)
		value := nativeEmitter.value(expression.Value)
		start, end := "0.0", "0.0"
		if expression.Start != nil {
			start = nativeEmitter.value(expression.Start)
		}
		if expression.End != nil {
			end = nativeEmitter.value(expression.End)
		}
		nativeEmitter.line(
			"adamic_array_fill(%s, %s, %s, %s, %t, %t);",
			array,
			borrowed(expression.Element, value),
			start,
			end,
			expression.Start != nil,
			expression.End != nil,
		)
		return array
	case ir.ArraySplice:
		return nativeEmitter.programArray(nativeEmitter.graphArray(fmt.Sprintf(
			"adamic_array_splice(%s, %s)",
			nativeEmitter.spliceArguments(expression),
			arrayElement(expression.Element),
		), expression.GraphTypes, expression.ProgramRegion), expression.ProgramRegion)
	case ir.ArrayFrom:
		return nativeEmitter.arrayFrom(expression)
	case ir.ArrayReverse:
		array := nativeEmitter.value(expression.Array)
		nativeEmitter.line("adamic_array_reverse(%s);", array)
		return array
	case ir.ArrayConcat:
		arrays := []string{nativeEmitter.value(expression.Array)}
		for _, other := range expression.Others {
			arrays = append(arrays, nativeEmitter.value(other))
		}
		return nativeEmitter.programArray(nativeEmitter.graphArray(fmt.Sprintf(
			"adamic_array_concat(%d, (adamic_array *const[]){%s}, %s)",
			len(arrays),
			strings.Join(arrays, ", "),
			arrayElement(expression.Element),
		), expression.GraphTypes, expression.ProgramRegion), expression.ProgramRegion)
	case ir.CheckedCast:
		object := nativeEmitter.temporary()
		nativeEmitter.line("adamic_object *%s = %s;", object, nativeEmitter.value(expression.Value))
		field := fmt.Sprintf(
			"adamic_object_field(%s, %s, &%s)->%s",
			object,
			cString(expression.Field),
			nativeEmitter.cache(),
			member(expression.FieldType),
		)
		if expression.CheckedFields {
			slot := nativeEmitter.temporary()
			nativeEmitter.line(
				"adamic_value %s = adamic_object_view(%s, %s, &%s, %d, %s, %s);",
				slot,
				object,
				cString(expression.Field),
				nativeEmitter.cache(),
				expression.FieldType,
				cString(map[ir.Type]string{
					ir.Number:  "number",
					ir.Boolean: "boolean",
					ir.String:  "string",
				}[expression.FieldType]),
				cString(expression.Field),
			)
			field = fmt.Sprintf("%s.%s", slot, member(expression.FieldType))
		}
		if expression.FieldType.IsReference() {
			field = fmt.Sprintf("((%s)%s)", cType(expression.FieldType), field)
		}
		tests := []string{}
		for _, allowed := range expression.Allowed {
			tests = append(
				tests,
				nativeEmitter.binary(ir.Equal, expression.FieldType, field, nativeEmitter.value(allowed)),
			)
		}
		nativeEmitter.line("if (!(%s)) {", strings.Join(tests, " || "))
		nativeEmitter.line("\tstatic const char message[] = %s;", cArray(expression.Message))
		nativeEmitter.line("\tadamic_panic(message, sizeof message - 1);")
		nativeEmitter.line("}")
		return object
	case ir.ArrayIndex:
		if expression.Array.Type().IsTypedArray() {
			array := nativeEmitter.value(expression.Array)
			index := nativeEmitter.value(expression.Index)
			lookup := "adamic_typed_array_get"
			if read, isRead := expression.Index.(ir.Read); isRead && nativeEmitter.integerCounter(read.Local) {
				lookup, index = "adamic_typed_array_get_integer", nativeEmitter.localName(read.Local)
			}
			return nativeEmitter.snapshot(ir.MaybeNumber, fmt.Sprintf("%s(%s, %s)", lookup, array, index))
		}
		slot := nativeEmitter.arrayIndexSlot(expression)
		if expression.Type().IsMaybe() {
			return nativeEmitter.snapshot(expression.Type(), maybeSlot(expression.Element, slot))
		}
		// Retained, so a write later in the statement can't free it from under its reader.
		return nativeEmitter.own(
			expression.Element,
			fmt.Sprintf("%s == NULL ? NULL : (%s)adamic_retain(%s->reference)", slot, cType(expression.Element), slot),
		)
	case ir.ArrayPop:
		array := nativeEmitter.temporary()
		nativeEmitter.line("adamic_array *%s = %s;", array, nativeEmitter.value(expression.Array))
		if expression.Type().IsMaybe() {
			popped := fmt.Sprintf("%s->elements[--%s->length].%s", array, array, member(expression.Element))
			if expression.Element == ir.MaybeNumber {
				popped = unslotted(ir.MaybeNumber, popped)
			} else {
				popped = maybe(expression.Type(), popped)
			}
			return nativeEmitter.snapshot(
				expression.Type(),
				fmt.Sprintf("%s->length == 0 ? %s : %s", array, zero(expression.Type()), popped),
			)
		}
		// The array's reference to the element becomes the statement's.
		popped := fmt.Sprintf("%s->elements[--%s->length].%s", array, array, member(expression.Element))
		if len(nativeEmitter.program.GraphTypes) != 0 {
			popped = fmt.Sprintf("adamic_graph_escape(%s, %s)", array, popped)
		}
		return nativeEmitter.own(expression.Element, fmt.Sprintf("%s->length == 0 ? NULL : %s", array, popped))
	case ir.MapEntries:
		pair := nativeEmitter.shapeOf([]string{"0", "1"}, []ir.Type{expression.KeyType, expression.ValueType})
		// map.c writes no representation bytes into a pair, so a run-time key read boxes a scalar slot
		// by the shape's registered types (union.c's keyed_tuple_slot), registered here as a literal's
		// are, not only once some literal of the same shape has been made.
		if nativeEmitter.dynamicProperties() {
			nativeEmitter.line("adamic_register_shape_types(&%s_metadata);", pair)
		}
		// A pair whose tuple type is a graph type is adopted as it's made, by its own plan (#dps0kp6),
		// unless the array goes to the Program region, which holds no graph member as MakeClosure's arm
		// keeps none.
		entries := "adamic_map_entries"
		if nativeEmitter.graphTypes(expression.PairGraphTypes) && !expression.ProgramRegion {
			entries = "adamic_map_entries_planned"
		}
		return nativeEmitter.programArray(nativeEmitter.graphArray(
			fmt.Sprintf("%s(%s, &%s)", entries, nativeEmitter.value(expression.Map), pair),
			expression.GraphTypes,
			expression.ProgramRegion,
		), expression.ProgramRegion)
	case ir.ArraySlice:
		array := nativeEmitter.value(expression.Array)
		arguments := []string{"0.0", "0.0"}
		for index, argument := range expression.Arguments {
			arguments[index] = nativeEmitter.value(argument)
		}
		return nativeEmitter.programArray(nativeEmitter.graphArray(fmt.Sprintf(
			"adamic_array_slice(%s, %s, %s, %t, %s)",
			array,
			arguments[0],
			arguments[1],
			len(expression.Arguments) == 2,
			arrayElement(expression.Element),
		), expression.GraphTypes, expression.ProgramRegion), expression.ProgramRegion)
	case ir.ArraySort:
		array := nativeEmitter.value(expression.Array)
		sort := "adamic_array_sort"
		if expression.Element == ir.MaybeNumber {
			sort = "adamic_array_sort_undefined_last"
		}
		// A comparator that throws stops the sort, which leaves the array as it was, as V8's does
		// (sort.c), and the throw goes on from here.
		if expression.Callback != nil {
			nativeEmitter.line(
				"%s(%s, %s, %s);",
				sort,
				array,
				nativeEmitter.closureComparator(expression),
				nativeEmitter.value(expression.Callback),
			)
			nativeEmitter.closureThrown()
			return array
		}
		nativeEmitter.line("%s(%s, %s, NULL);", sort, array, nativeEmitter.comparator(expression))
		if nativeEmitter.program.ClosureMayThrow(expression) {
			nativeEmitter.checkThrown()
		}
		return array
	case ir.CodePoints:
		return nativeEmitter.own(
			ir.Array,
			fmt.Sprintf("adamic_string_code_points(%s)", nativeEmitter.value(expression.Value)),
		)
	case ir.StringIndex:
		value := nativeEmitter.value(expression.Value)
		index := nativeEmitter.value(expression.Index)
		return nativeEmitter.own(ir.String, fmt.Sprintf("adamic_string_at(%s, %s)", value, index))
	case ir.StringCall:
		return nativeEmitter.stringCall(expression)
	case ir.Trim:
		return nativeEmitter.own(
			ir.String,
			fmt.Sprintf("adamic_string_trim(%s)", nativeEmitter.value(expression.Value)),
		)
	case ir.StringIterator:
		return nativeEmitter.own(
			ir.Object,
			fmt.Sprintf("adamic_string_iterator(%s)", nativeEmitter.value(expression.Value)),
		)
	case ir.CollectionIterator:
		return nativeEmitter.collectionIterator(expression)
	case ir.IntlCollatorCompareValue:
		// The collator is borrowed for the read; its #compare closure comes back owned (library_intl.c).
		return nativeEmitter.own(
			ir.Closure,
			fmt.Sprintf("adamic_intl_collator_compare(%s)", nativeEmitter.value(expression.Collator)),
		)
	case ir.IntlCollatorNew:
		// The locale is borrowed for the call; the collator, and the compare closure it holds, come
		// back owned (library_intl.c).
		return nativeEmitter.own(
			ir.Object,
			fmt.Sprintf("adamic_intl_collator_new(%s)", nativeEmitter.value(expression.Locale)),
		)
	case ir.MapNew:
		entries := make([][2]string, 0, len(expression.Entries))
		for _, entry := range expression.Entries {
			entries = append(entries, [2]string{nativeEmitter.value(entry[0]), nativeEmitter.value(entry[1])})
		}
		var pairs string
		if expression.Pairs != nil {
			pairs = nativeEmitter.value(expression.Pairs)
		}
		created := nativeEmitter.own(ir.Map, newMap(expression.Key, expression.Value.IsReference()))
		nativeEmitter.adoptGraph(
			created,
			"sizeof *"+created,
			nativeEmitter.graphTypes(expression.GraphTypes) && !expression.ProgramRegion,
		)
		nativeEmitter.adoptProgram(created, "sizeof *"+created, expression.ProgramRegion)
		for _, entry := range entries {
			nativeEmitter.line(
				"adamic_map_set(%s, %s, %s);",
				created,
				nativeEmitter.heldIn(created, expression.Key, entry[0]),
				nativeEmitter.heldIn(created, expression.Value, entry[1]),
			)
		}
		if expression.Pairs != nil {
			nativeEmitter.line("adamic_map_add_pairs(%s, %s);", created, pairs)
		}
		return created
	case ir.MapKeys:
		return nativeEmitter.programArray(nativeEmitter.graphArray(
			fmt.Sprintf("adamic_map_keys(%s, %s)", nativeEmitter.value(expression.Map), arrayElement(expression.Key)),
			expression.GraphTypes,
			expression.ProgramRegion,
		), expression.ProgramRegion)
	case ir.MapValues:
		return nativeEmitter.programArray(nativeEmitter.graphArray(fmt.Sprintf(
			"adamic_map_values(%s, %s)",
			nativeEmitter.value(expression.Map),
			arrayElement(expression.Value),
		), expression.GraphTypes, expression.ProgramRegion), expression.ProgramRegion)
	case ir.MapClear:
		nativeEmitter.line("adamic_map_clear(%s);", nativeEmitter.value(expression.Map))
		return "0"
	case ir.MapForEach:
		return nativeEmitter.mapForEach(expression)
	case ir.SetNew:
		var values string
		if expression.Values != nil {
			values = nativeEmitter.value(expression.Values)
		}
		created := nativeEmitter.own(ir.Map, newMap(expression.Element, false))
		nativeEmitter.adoptGraph(
			created,
			"sizeof *"+created,
			nativeEmitter.graphTypes(expression.GraphTypes) && !expression.ProgramRegion,
		)
		nativeEmitter.adoptProgram(created, "sizeof *"+created, expression.ProgramRegion)
		if expression.Values != nil {
			nativeEmitter.line("adamic_set_add_all(%s, %s);", created, values)
		}
		return created
	case ir.SetAdd:
		set := nativeEmitter.value(expression.Set)
		value := nativeEmitter.value(expression.Value)
		nativeEmitter.line(
			"adamic_map_set(%s, %s, (adamic_value){.number = 0});",
			set,
			nativeEmitter.heldIn(set, expression.Element, value),
		)
		return set
	case ir.SetValues:
		return nativeEmitter.programArray(nativeEmitter.graphArray(fmt.Sprintf(
			"adamic_set_values(%s, %s)",
			nativeEmitter.value(expression.Set),
			arrayElement(expression.Element),
		), expression.GraphTypes, expression.ProgramRegion), expression.ProgramRegion)
	case ir.MapGet:
		slot := nativeEmitter.mapGetSlot(expression)
		if expression.Type().IsMaybe() {
			return nativeEmitter.snapshot(expression.Type(), maybeSlot(expression.ValueType, slot))
		}
		// Retained, so a set later in the same statement can't free it from under its reader.
		return nativeEmitter.own(
			expression.ValueType,
			fmt.Sprintf("%s == NULL ? NULL : adamic_retain(%s->%s)", slot, slot, member(expression.ValueType)),
		)
	case ir.MapSet:
		object := nativeEmitter.value(expression.Map)
		key := nativeEmitter.value(expression.Key)
		value := nativeEmitter.value(expression.Value)
		nativeEmitter.line(
			"adamic_map_set(%s, %s, %s);",
			object,
			nativeEmitter.heldIn(object, expression.KeyType, key),
			nativeEmitter.heldIn(object, expression.ValueType, value),
		)
		return object
	case ir.MapHas:
		object := nativeEmitter.value(expression.Map)
		key := nativeEmitter.value(expression.Key)
		return nativeEmitter.snapshot(
			ir.Boolean,
			fmt.Sprintf("(adamic_map_get(%s, %s) != NULL)", object, borrowed(expression.KeyType, key)),
		)
	case ir.MapDelete:
		object := nativeEmitter.value(expression.Map)
		key := nativeEmitter.value(expression.Key)
		result := nativeEmitter.temporary()
		nativeEmitter.line("bool %s = adamic_map_delete(%s, %s);", result, object, borrowed(expression.KeyType, key))
		return result
	case ir.MapSize:
		return nativeEmitter.snapshot(ir.Number, fmt.Sprintf("(double)%s->count", nativeEmitter.value(expression.Map)))
	case ir.WeakCollectionNew:
		// Never adopted into a graph or a Program region: its keys' handles name it by address
		// (weak_collection.c), which a move would leave naming freed memory.
		return nativeEmitter.own(
			ir.WeakCollection,
			fmt.Sprintf("adamic_weak_map_new(%t, %t)", expression.Set, expression.Value.IsReference()),
		)
	case ir.WeakSetAdd:
		// adamic_weak_key makes the key's handle if it has none and hands it over retained, and the store
		// takes that count for the entry (or lets it go, the key already in): the key itself is borrowed
		// and keeps no count from the set. A set keeps no value, so it's stored as nothing.
		set := nativeEmitter.value(expression.Set)
		key := nativeEmitter.value(expression.Key)
		nativeEmitter.line("adamic_weak_map_store(%s, adamic_weak_key(%s), (adamic_value){0});", set, key)
		return set
	case ir.WeakMapSet:
		// The key is borrowed, as add's is: adamic_weak_key hands over its handle retained, and the store
		// takes that count for the entry (or lets it go, the key already in). The store takes the value's
		// count too (weak_collection.c), so a string is retained for it, the map's own until the entry goes
		// or is replaced, and a number or a boolean is held in its slot. The map is new'd with
		// value_is_reference true exactly when its values are strings, so its free and forget let go of them.
		collection := nativeEmitter.value(expression.Map)
		key := nativeEmitter.value(expression.Key)
		value := nativeEmitter.value(expression.Value)
		held := borrowed(expression.ValueType, value)
		if expression.ValueType.IsReference() {
			held = fmt.Sprintf("(adamic_value){.reference = %s}", retained(value))
		}
		nativeEmitter.line("adamic_weak_map_store(%s, adamic_weak_key(%s), %s);", collection, key, held)
		return collection
	case ir.WeakMapGet:
		// A missing handle or a missing entry is undefined, read from the slot as Map's get reads its own: a
		// number or a boolean as a Maybe pair, a string as itself, retained, since the map's is borrowed and a
		// set or a freed key later in the statement could let go of it from under its reader.
		slot := nativeEmitter.weakMapGetSlot(expression)
		if expression.Type().IsMaybe() {
			return nativeEmitter.snapshot(expression.Type(), maybeSlot(expression.ValueType, slot))
		}
		return nativeEmitter.own(
			expression.ValueType,
			fmt.Sprintf("%s == NULL ? NULL : adamic_retain(%s->reference)", slot, slot),
		)
	case ir.WeakCollectionHas:
		// A key with no handle was never in any collection: adamic_weak_key_find gives `NULL`, which the
		// lookup answers false.
		collection := nativeEmitter.value(expression.Collection)
		key := nativeEmitter.value(expression.Key)
		return nativeEmitter.snapshot(
			ir.Boolean,
			fmt.Sprintf("adamic_weak_map_lookup(%s, adamic_weak_key_find(%s), NULL)", collection, key),
		)
	case ir.WeakCollectionDelete:
		collection := nativeEmitter.value(expression.Collection)
		key := nativeEmitter.value(expression.Key)
		result := nativeEmitter.temporary()
		nativeEmitter.line("bool %s = adamic_weak_map_remove(%s, adamic_weak_key_find(%s));", result, collection, key)
		return result
	case ir.HasOwn:
		return nativeEmitter.snapshot(ir.Boolean, fmt.Sprintf(
			"adamic_object_has(%s, %s)",
			nativeEmitter.value(expression.Object),
			nativeEmitter.value(expression.Key),
		))
	case ir.ParallelMap:
		return nativeEmitter.parallelMap(expression)
	case ir.ReadTextFile:
		return nativeEmitter.own(
			ir.Object,
			fmt.Sprintf("adamic_read_text_file(%s)", nativeEmitter.value(expression.Path)),
		)
	case ir.ProgramArguments:
		return nativeEmitter.own(ir.Array, "adamic_program_arguments()")
	case ir.Utf8Length:
		return fmt.Sprintf("adamic_utf8_length(%s)", nativeEmitter.value(expression.Text))
	case ir.Utf8At:
		text := nativeEmitter.value(expression.Text)
		return nativeEmitter.snapshot(
			ir.Number,
			fmt.Sprintf("adamic_utf8_at(%s, %s)", text, nativeEmitter.value(expression.Index)),
		)
	case ir.ReadDirectory:
		return nativeEmitter.own(
			ir.Object,
			fmt.Sprintf("adamic_read_directory(%s)", nativeEmitter.value(expression.Path)),
		)
	case ir.FileStatus:
		return nativeEmitter.own(ir.Object, fmt.Sprintf("adamic_file_status(%s)", nativeEmitter.value(expression.Path)))
	case ir.WriteTextFile:
		path := nativeEmitter.value(expression.Path)
		text := nativeEmitter.value(expression.Text)
		return nativeEmitter.own(ir.Object, fmt.Sprintf("adamic_write_text_file(%s, %s)", path, text))
	case ir.ArrayPush:
		array := nativeEmitter.value(expression.Array)
		value := nativeEmitter.value(expression.Value)
		if expression.Element.IsReference() {
			value = nativeEmitter.heldReferenceIn(array, value)
		}
		// The append happens here, in JavaScript's order, and the new length is the value.
		nativeEmitter.line(
			"adamic_array_push(%s, (adamic_value){.%s = %s});",
			array,
			member(expression.Element),
			slotted(expression.Element, value),
		)
		length := nativeEmitter.temporary()
		nativeEmitter.line("double %s = (double)%s->length;", length, array)
		return length
	case ir.ArrayJoin:
		if expression.Depth > 0 {
			return nativeEmitter.libraryArrayJoin(expression)
		}
		array := nativeEmitter.value(expression.Array)
		separator := nativeEmitter.value(expression.Separator)
		result := nativeEmitter.own(
			ir.String,
			fmt.Sprintf("adamic_array_join(%s, %s, %s)", array, separator, joinKind(expression.Element)),
		)
		// Past V8's longest, a RangeError is pending and the result empty, let go with the rest.
		nativeEmitter.checkThrown()
		return result
	case ir.ArrayLiteral:
		if len(expression.Metadata) != 0 {
			return nativeEmitter.nodeArrayLiteral(expression)
		}
		if array, ok := nativeEmitter.constantRecords(expression); ok {
			return array
		}
		if spread, ok := nativeEmitter.spreadArray(expression); ok {
			return spread
		}
		if expression.Spread != nil {
			// A spread is iterated where it stands, before the elements after it are evaluated, so the
			// array is made first (which nothing can see) and each element appended as it comes.
			array := nativeEmitter.own(
				ir.Array,
				fmt.Sprintf("adamic_array_make(0, %s)", arrayElement(expression.Element)),
			)
			nativeEmitter.adoptGraph(
				array,
				"sizeof *"+array,
				nativeEmitter.graphTypes(expression.GraphTypes) && !expression.ProgramRegion,
			)
			nativeEmitter.adoptProgram(array, "sizeof *"+array, expression.ProgramRegion)
			for index, element := range expression.Elements {
				value := nativeEmitter.value(element)
				switch {
				case expression.Spread[index]:
					nativeEmitter.line("adamic_array_append(%s, %s);", array, value)
				case expression.Element.IsReference():
					nativeEmitter.line(
						"adamic_array_push(%s, (adamic_value){.reference = %s});",
						array,
						nativeEmitter.heldReferenceIn(array, value),
					)
				default:
					nativeEmitter.line(
						"adamic_array_push(%s, (adamic_value){.%s = %s});",
						array,
						member(expression.Element),
						slotted(expression.Element, value),
					)
				}
			}
			return array
		}
		if array, constant := nativeEmitter.constantArray(expression); constant {
			return array
		}
		elements := make([]string, 0, len(expression.Elements))
		for _, element := range expression.Elements {
			elements = append(elements, nativeEmitter.value(element))
		}
		array := nativeEmitter.own(
			ir.Array,
			fmt.Sprintf("adamic_array_make(%d, %s)", len(elements), arrayElement(expression.Element)),
		)
		nativeEmitter.adoptGraph(
			array,
			"sizeof *"+array,
			nativeEmitter.graphTypes(expression.GraphTypes) && !expression.ProgramRegion,
		)
		nativeEmitter.adoptProgram(array, "sizeof *"+array, expression.ProgramRegion)
		for _, element := range elements {
			if expression.Element.IsReference() {
				element = nativeEmitter.heldReferenceIn(array, element)
			}
			nativeEmitter.line(
				"adamic_array_push(%s, (adamic_value){.%s = %s});",
				array,
				member(expression.Element),
				slotted(expression.Element, element),
			)
		}
		return array
	case ir.FunctionLength:
		// Read the Adamic closure's runtime source arity, not its adapter's parameters.
		value := nativeEmitter.value(expression.Function)
		if expression.Optional {
			return nativeEmitter.snapshot(ir.MaybeNumber, fmt.Sprintf(
				"(%s == NULL ? %s : (adamic_maybe_number){true, (double)%s->source_length})",
				value,
				zero(ir.MaybeNumber),
				value,
			))
		}
		return nativeEmitter.snapshot(ir.Number, fmt.Sprintf("(double)%s->source_length", value))
	case ir.Length:
		if expression.Array.Type().IsTypedArray() {
			array := nativeEmitter.value(expression.Array)
			length := fmt.Sprintf("adamic_typed_array_length(%s)", array)
			if expression.Optional {
				return nativeEmitter.snapshot(ir.MaybeNumber, fmt.Sprintf(
					"(%s == NULL ? %s : (adamic_maybe_number){true, %s})",
					array,
					zero(ir.MaybeNumber),
					length,
				))
			}
			return nativeEmitter.snapshot(ir.Number, length)
		}
		if expression.Optional {
			array := nativeEmitter.value(expression.Array)
			return nativeEmitter.snapshot(ir.MaybeNumber, fmt.Sprintf(
				"(%s == NULL ? %s : (adamic_maybe_number){true, (double)%s->length})",
				array,
				zero(ir.MaybeNumber),
				array,
			))
		}
		return nativeEmitter.snapshot(
			ir.Number,
			fmt.Sprintf("(double)%s->length", nativeEmitter.value(expression.Array)),
		)
	case ir.JSONEncode:
		return nativeEmitter.jsonEncode(expression)
	case ir.JSONDecode:
		return nativeEmitter.jsonDecode(expression)
	case ir.JSONStringify:
		return nativeEmitter.jsonStringify(expression)
	case ir.JSONNull:
		return "NULL"
	case ir.MathCall:
		return nativeEmitter.mathCall(expression)
	case ir.StringFromCodes:
		function := "adamic_string_from_char_codes"
		if expression.CodePoints {
			function = "adamic_string_from_code_points"
		}
		var result string
		if expression.Spread != nil {
			result = nativeEmitter.own(
				ir.String,
				fmt.Sprintf("%s_of(%s)", function, nativeEmitter.value(expression.Spread)),
			)
		} else {
			codes := make([]string, 0, len(expression.Codes))
			for _, code := range expression.Codes {
				codes = append(codes, nativeEmitter.value(code))
			}
			if len(codes) == 0 {
				result = nativeEmitter.own(ir.String, function+"(0, NULL)")
			} else {
				result = nativeEmitter.own(
					ir.String,
					fmt.Sprintf("%s(%d, (const double[]){%s})", function, len(codes), strings.Join(codes, ", ")),
				)
			}
		}
		// A code point out of range leaves a RangeError pending, and an empty result, let go with the
		// rest (from_codes.c).
		if expression.MayThrow() {
			nativeEmitter.checkThrown()
		}
		return result
	case ir.RecordCoalesce:
		return nativeEmitter.recordCoalesce(expression)
	case ir.RecordCall:
		return nativeEmitter.recordCall(expression)
	case ir.RecordLiteral:
		return nativeEmitter.dictionaryLiteral(expression)
	case ir.ObjectCall:
		return nativeEmitter.objectCall(expression)
	case ir.NumberCall:
		if expression.Function == "toBoolean" && len(expression.Arguments) == 1 {
			if present, ok := nativeEmitter.optionalFunctionPresence(expression.Arguments[0]); ok {
				return present
			}
		}
		if value, known := nativeEmitter.libraryNumberCall(expression); known {
			return value
		}
		arguments := []string{}
		for _, argument := range expression.Arguments {
			arguments = append(arguments, nativeEmitter.value(argument))
		}
		switch expression.Function {
		case "parseInt":
			// A radix left out is undefined, which ToInt32 makes 0: detect it from the text.
			radix := "0.0"
			if len(arguments) == 2 {
				radix = arguments[1]
			}
			return nativeEmitter.snapshot(
				ir.Number,
				fmt.Sprintf("adamic_number_parse_int(%s, %s)", arguments[0], radix),
			)
		case "parseFloat":
			return nativeEmitter.snapshot(ir.Number, fmt.Sprintf("adamic_number_parse_float(%s)", arguments[0]))
		case "isNaN":
			return fmt.Sprintf("isnan(%s)", arguments[0])
		case "isFinite":
			return fmt.Sprintf("isfinite(%s)", arguments[0])
		case "isInteger":
			return fmt.Sprintf("(isfinite(%s) && trunc(%s) == %s)", arguments[0], arguments[0], arguments[0])
		}
		return fmt.Sprintf(
			"(isfinite(%s) && trunc(%s) == %s && fabs(%s) <= 9007199254740991.0)",
			arguments[0],
			arguments[0],
			arguments[0],
			arguments[0],
		)
	case ir.ToFixed:
		value := nativeEmitter.value(expression.Value)
		digits := nativeEmitter.value(expression.Digits)
		result := nativeEmitter.own(ir.String, fmt.Sprintf("adamic_number_to_fixed(%s, %s)", value, digits))
		// Digits out of range leave a RangeError pending, and an empty result, let go with the rest.
		if expression.MayThrow() {
			nativeEmitter.checkThrown()
		}
		return result
	case ir.NumberFormat:
		return nativeEmitter.numberFormat(expression)
	}
	// Invariant: the switch above names every ir.Expression lowering makes; one with no case has no C
	// yet, and emitting nothing for it would compile a program missing the expression's effects.
	panic(fmt.Sprintf("native: no C for %T", expression))
}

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

func (nativeEmitter *emitter) binary(operator ir.Operator, operandType ir.Type, left string, right string) string {
	switch {
	case operator == ir.Remainder:
		// JavaScript's % is C's fmod: truncated, with the sign of the dividend.
		return fmt.Sprintf("fmod(%s, %s)", left, right)
	case operator == ir.Power:
		return fmt.Sprintf("adamic_power(%s, %s)", left, right)
	case cBitwise[operator] != "":
		return fmt.Sprintf("%s(%s, %s)", cBitwise[operator], left, right)
	case operandType == ir.String &&
		(operator == ir.Less || operator == ir.LessOrEqual || operator == ir.Greater || operator == ir.GreaterOrEqual):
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
		return nativeEmitter.scalarEquality(operator, operandType, left, right)
	}
	return fmt.Sprintf("(%s %s %s)", left, cOperators[operator], right)
}

func (nativeEmitter *emitter) makeClosure(expression ir.MakeClosure, bound bool, graphTypes []int) string {
	target := nativeEmitter.program.Functions[expression.Function]
	environment := target.Environment
	if !bound && target.NestedParent > 0 {
		identity := nativeEmitter.program.Functions[target.NestedParent-1].FrameIdentity
		if identity > 0 {
			cells := make([]string, 0, len(environment))
			for _, local := range environment {
				cells = append(cells, nativeEmitter.cellReference(local))
			}
			constructor := "adamic_closure_canonical"
			if nativeEmitter.program.PackedCountNeeded(expression.Function) {
				constructor = "adamic_counted_closure_canonical"
			}
			if target.GraphClosure {
				constructor += "_graph"
			}
			discard := ""
			if nativeEmitter.closureDiscards {
				// Stored once, where the closure is made, not on each return of the cached one.
				discard = ", " + nativeEmitter.discardOf(expression.Function)
			}
			closure := nativeEmitter.own(ir.Closure, fmt.Sprintf(
				"%s(%s, %s, %d, (adamic_cell *const[]){%s}%s)",
				constructor,
				nativeEmitter.cellReference(identity-1),
				nativeEmitter.functionName(expression.Function),
				len(environment),
				strings.Join(cells, ", "),
				discard,
			))
			nativeEmitter.line("%s->source_length = %d;", closure, target.SourceLength)
			return closure
		}
	}
	constructor := "adamic_closure_new"
	if bound {
		constructor = "adamic_bound_closure_new"
	}
	if nativeEmitter.program.PackedCountNeeded(expression.Function) {
		constructor = "adamic_counted_closure_new"
		if bound {
			constructor = "adamic_counted_bound_closure_new"
		}
	}
	closure := nativeEmitter.own(
		ir.Closure,
		fmt.Sprintf("%s(%s, %d)", constructor, nativeEmitter.functionName(expression.Function), len(environment)),
	)
	nativeEmitter.line("%s->source_length = %d;", closure, target.SourceLength)
	if nativeEmitter.program.Functions[expression.Function].Receiver {
		nativeEmitter.line("%s->receiver = true;", closure)
	}
	nativeEmitter.closureDiscard(closure, expression.Function)
	nativeEmitter.adoptGraph(
		closure,
		fmt.Sprintf(
			"sizeof *%s + %d * sizeof(adamic_cell *)",
			closure,
			len(environment),
		),
		(target.GraphClosure || nativeEmitter.graphTypes(graphTypes)) &&
			!expression.ProgramRegion &&
			!target.ProgramRegion,
	)
	nativeEmitter.adoptProgram(
		closure,
		fmt.Sprintf("sizeof *%s + %d * sizeof %s->cells[0]", closure, len(environment), closure),
		expression.ProgramRegion || target.ProgramRegion,
	)
	for index, local := range environment {
		nativeEmitter.line(
			"%s->cells[%d] = %s;",
			closure,
			index,
			nativeEmitter.heldReferenceIn(closure, nativeEmitter.cellReference(local)),
		)
	}
	return closure
}

// bindAbsentMessage is what Node throws for value.weigh.bind(value) where value holds no weigh, measured on
// Node 24.19 (#8vptg16, J-0rft329): a TypeError, which checkDefinedWhen throws for the prefix.
const bindAbsentMessage = "TypeError: Cannot read properties of undefined (reading 'bind')"

// Lookup precedes every fixed argument. The own closure is held independently
// of the object, so replacing its field cannot retarget an existing binding.
func (nativeEmitter *emitter) boundMethod(expression ir.BoundMethod) string {
	object := nativeEmitter.snapshot(ir.Object, nativeEmitter.value(expression.Object))
	method := nativeEmitter.temporary()
	if nativeEmitter.program.ClosureConventionNeeded() {
		nativeEmitter.line("adamic_method_entry %s = {0};", method)
	} else {
		nativeEmitter.line("adamic_method_entry %s = NULL;", method)
	}
	target := nativeEmitter.own(ir.Closure, fmt.Sprintf(
		"adamic_retain(adamic_object_callee(%s, %s, &%s, &%s))",
		object,
		cString(expression.Name),
		nativeEmitter.cache(),
		method,
	))
	if expression.Optional {
		// A nullable union distinguishes null from undefined with the shared sentinel.
		nativeEmitter.line(
			"if ((adamic_heap *)%s == &adamic_null) { adamic_release(%s); %s = NULL; }",
			target,
			target,
			target,
		)
	}
	makeValue := func() string {
		arguments := []string{target, object}
		for _, fixed := range expression.Fixed {
			arguments = append(arguments, nativeEmitter.value(fixed))
		}
		result := nativeEmitter.own(
			ir.Closure,
			fmt.Sprintf("%s(%s)", nativeEmitter.functionName(expression.Factory), strings.Join(arguments, ", ")),
		)
		nativeEmitter.line(
			"if (%s != NULL) %s->source_length = %s->source_length > %d ? %s->source_length - %d : 0;",
			target,
			result,
			target,
			len(expression.Fixed),
			target,
			len(expression.Fixed),
		)
		if nativeEmitter.program.ClosureConventionNeeded() {
			nativeEmitter.line("%s->bound_method_storage.counted = %s.counted;", result, method)
			nativeEmitter.line("if (%s.counted) {", method)
			nativeEmitter.line("%s->bound_method_storage.counted_code = %s.counted_code;", result, method)
			nativeEmitter.line("} else {")
			nativeEmitter.line("%s->bound_method_storage.code = %s.code;", result, method)
			nativeEmitter.line("}")
		} else {
			nativeEmitter.line("%s->bound_method_storage.counted = false;", result)
			nativeEmitter.line("%s->bound_method_storage.code = %s;", result, method)
		}
		return result
	}
	if !expression.Optional {
		// A non-optional bind of a method the receiver doesn't hold, such as a spread's copy seen as a type
		// declaring one, found nothing: no closure and no method code. It throws here, before any fixed
		// argument runs, what Node throws reading bind off undefined, a TypeError a catch takes (#8vptg16),
		// rather than leave the bound closure a null code pointer to call (#1k4z29h). Lowering and the flow
		// graph count it as a throw (ir.BoundMethod's Throws).
		nativeEmitter.checkDefinedWhen(
			fmt.Sprintf("%s == NULL && !(%s)", target, nativeEmitter.methodPresent(method)),
			bindAbsentMessage,
		)
		return makeValue()
	}
	text, value, owned := nativeEmitter.asideWith(makeValue)
	result := nativeEmitter.temporary()
	nativeEmitter.line("adamic_closure *%s = NULL;", result)
	present := nativeEmitter.methodPresent(method)
	nativeEmitter.line("if (%s != NULL || %s) {", target, present)
	nativeEmitter.out.WriteString(text)
	nativeEmitter.line("%s = %s;", result, retained(value))
	for index := len(owned) - 1; index >= 0; index-- {
		nativeEmitter.line("adamic_release(%s);", owned[index])
	}
	nativeEmitter.line("}")
	nativeEmitter.owned = append(nativeEmitter.owned, result)
	return result
}
