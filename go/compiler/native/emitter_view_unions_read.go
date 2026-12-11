package native

import "github.com/system-inc/adamic/go/compiler/ir"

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
