package native

import (
	"fmt"
	"github.com/system-inc/adamic/internal/ir"
)

func init() { checkedViewReadAdapter = readUnionViewAt }

// Registration alone is not admission. Each handled read carries a complete
// contract and runs the selector before returning any payload to its caller.
// evaluated is the receiver already evaluated, or empty for property.Object to be evaluated here.
//
// Mutates: emitter is the emitter this read writes its C to, whose declarations take the union headers it includes.
func readUnionViewAt(emitter *emitter, property ir.Property, evaluated string) (string, bool) {
	id := property.ViewContract
	if id <= 0 || int(id) > len(emitter.program.ViewContracts) {
		return "", false
	}
	contract := emitter.program.ViewContracts[id-1]
	if contract.Kind != ir.ViewUnion &&
		!contract.FixedTuple &&
		!(contract.Kind == ir.ViewCallable && contract.ProducerCertified) {
		return "", false
	}
	// An absent optional field reads undefined, so its declared union has to hold undefined. A
	// callable's recorded signature has no undefined to stand for.
	if contract.Unsupported != "" ||
		property.Absent && !contract.Undefined ||
		(property.Optional || property.Absent) && contract.Of == ir.Closure ||
		property.Method {
		// Invariant: lowering admits a union view read only on a supported contract that fits the read: an
		// absent field's union holds undefined, a callable field is never optional, and no method reads here.
		panic("compiler bug: unavailable checked union read")
	}
	emitter.declarations = append(emitter.declarations, "#include \"view_unions_mixed.h\"")
	emitter.declarations = append(emitter.declarations, "#include \"view_callables_contract.h\"")
	object := evaluated
	if object == "" {
		object = emitter.value(property.Object)
	}
	snapshot := emitter.temporary()
	if property.Optional {
		// ?. reads undefined from an absent receiver before any slot is looked at. A present one is
		// checked as any other read is.
		receiver := emitter.temporary()
		emitter.line("%s %s = %s;", cType(property.Object.Type()), receiver, object)
		emitter.line(
			"adamic_view_union_value %s = %s == NULL ? (adamic_view_union_value){adamic_view_union_undefined, {.reference = NULL}} : adamic_object_view_union_snapshot(%s, %s, &%s, %s, %s, %t);",
			snapshot,
			receiver,
			receiver,
			cString(property.Name),
			emitter.cache(),
			cString(property.View),
			cString(contract.Name),
			property.Absent,
		)
		object = receiver
	} else {
		emitter.line(
			"adamic_view_union_value %s = adamic_object_view_union_snapshot(%s, %s, &%s, %s, %s, %t);",
			snapshot,
			object,
			cString(property.Name),
			emitter.cache(),
			cString(property.View),
			cString(contract.Name),
			property.Absent,
		)
	}
	// An unknown physical slot cannot be interpreted or counted as a reference.
	emitter.line("if (%s.kind == adamic_view_union_unknown) {", snapshot)
	emitter.line(
		"(void)adamic_view_mixed_union_select(&%s, NULL, 0, NULL, NULL, %s, %s);",
		snapshot,
		cString(property.View),
		cString(contract.Name),
	)
	emitter.line("}")
	boxed := emitter.temporary()
	emitter.line("adamic_heap *%s;", boxed)
	emitter.line(
		"if (%s.kind == adamic_view_union_number) %s = adamic_box_number(%s.payload.number);",
		snapshot,
		boxed,
		snapshot,
	)
	emitter.line(
		"else if (%s.kind == adamic_view_union_boolean) %s = %s.payload.boolean ? (adamic_heap *)&adamic_box_true : (adamic_heap *)&adamic_box_false;",
		snapshot,
		boxed,
		snapshot,
	)
	emitter.line("else if (%s.kind == adamic_view_union_null) %s = &adamic_null;", snapshot, boxed)
	emitter.line(
		"else if (%s.kind >= adamic_view_union_string && %s.kind <= adamic_view_union_function) %s = adamic_retain(%s.payload.reference);",
		snapshot,
		snapshot,
		boxed,
		snapshot,
	)
	emitter.line("else %s = NULL;", boxed)
	value := emitter.own(ir.Union, boxed)
	if contract.Of == ir.Closure {
		recorded := emitter.temporary()
		emitter.line("const adamic_callable_signature *%s = NULL;", recorded)
		for _, producer := range emitter.unionCallableProducers() {
			emitter.line(
				"if (%s.kind == adamic_view_union_function && %s) %s = %s;",
				snapshot,
				emitter.unionClosureCodeIdentity("((adamic_closure *)"+value+")", producer.Function),
				recorded,
				producer.Signature,
			)
		}
		expected := emitter.untaggedCallableUnionExpected(property, recorded, emitter.unionCallableExpected(property))
		emitter.certifyUntaggedCallableRecorded(property, "((adamic_closure *)"+value+")", recorded, expected)
		emitter.line(
			"(void)adamic_view_callable_shape(%s, %s, %s, %s, false);",
			value,
			recorded,
			expected,
			cString(property.View),
		)
		return fmt.Sprintf("((adamic_closure *)%s)", value), true
	}
	if property.Of.IsMaybe() {
		emitter.checkMaybeUnionView(property, object, value, snapshot)
		kind, payload := "adamic_view_union_number", "number"
		if property.Of == ir.MaybeBoolean {
			kind, payload = "adamic_view_union_boolean", "boolean"
		}
		// Select the payload only after checking its kind. A missing value has
		// its own presence bit, distinct from a present zero or false.
		return emitter.snapshot(property.Of, fmt.Sprintf(
			"(%s.kind == %s ? %s : %s)",
			snapshot,
			kind,
			maybe(property.Of, snapshot+".payload."+payload),
			zero(property.Of),
		)), true
	}
	// Membership is the guarantee: it stops a value of the wrong kind and an object of the wrong
	// shape alike. The kind check below is the cast's backstop, so a value read as one
	// representation is that representation even where membership has nothing to tell apart.
	emitter.presentReceiver(property, object, func() { emitter.viewUntaggedObjectUnion(property, value) })
	if property.Of == ir.Union {
		return value, true
	}
	if property.Of == ir.Object || property.Of == ir.Array || property.Of == ir.Closure || property.Of == ir.String {
		kind := map[ir.Type]string{
			ir.Object:  "adamic_view_union_object",
			ir.Array:   "adamic_view_union_array",
			ir.Closure: "adamic_view_union_function",
			ir.String:  "adamic_view_union_string",
		}[property.Of]
		allowNull := contract.Null && property.Of == contract.Of
		emitter.line(
			"if (%s.kind != %s && !(%s && %s.kind == adamic_view_union_undefined) && !(%t && %s.kind == adamic_view_union_null)) { (void)adamic_view_mixed_union_select(&%s, NULL, 0, NULL, NULL, %s, %s); }",
			snapshot,
			kind,
			allowUndefined(contract, property, object),
			snapshot,
			allowNull,
			snapshot,
			snapshot,
			cString(property.View),
			cString(contract.Name),
		)
		if allowNull {
			return fmt.Sprintf("((%s)(%s == &adamic_null ? NULL : %s))", cType(property.Of), value, value), true
		}
		return fmt.Sprintf("((%s)%s)", cType(property.Of), value), true
	}
	// Invariant: lowering reads a union narrowed to a bare number or boolean through a checked conversion,
	// never as a view read of that type, so a read here is a union, a maybe scalar or a reference.
	panic("compiler bug: narrowed scalar union view requires a checked conversion")
}

// Membership proves the declared union; the kind check also protects a read
// whose checker representation has narrowed that union to one maybe scalar.
func (nativeEmitter *emitter) checkMaybeUnionView(property ir.Property, object, value, snapshot string) {
	nativeEmitter.presentReceiver(property, object, func() { nativeEmitter.viewUntaggedObjectUnion(property, value) })
	contract := nativeEmitter.program.ViewContracts[property.ViewContract-1]
	kind := "adamic_view_union_number"
	if property.Of == ir.MaybeBoolean {
		kind = "adamic_view_union_boolean"
	}
	nativeEmitter.line(
		"if (%s.kind != %s && !(%s && %s.kind == adamic_view_union_undefined)) { (void)adamic_view_mixed_union_select(&%s, NULL, 0, NULL, NULL, %s, %s); }",
		snapshot,
		kind,
		allowUndefined(contract, property, object),
		snapshot,
		snapshot,
		cString(property.View),
		cString(contract.Name),
	)
}

// allowUndefined says, in C, when a read may give undefined: when the contract holds it for the
// representation read, or, through ?., when the receiver is absent.
func allowUndefined(contract ir.ViewContract, property ir.Property, object string) string {
	allowed := fmt.Sprint(contract.Undefined && property.Of == contract.Of)
	if property.Optional {
		return "(" + allowed + " || " + object + " == NULL)"
	}
	return allowed
}

// presentReceiver emits check only for a receiver that is there: ?. through an absent one has read
// undefined, which a contract without undefined would refuse.
func (nativeEmitter *emitter) presentReceiver(property ir.Property, object string, check func()) {
	if !property.Optional {
		check()
		return
	}
	nativeEmitter.line("if (%s != NULL) {", object)
	check()
	nativeEmitter.line("}")
}
