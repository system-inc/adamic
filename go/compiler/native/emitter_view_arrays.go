package native

import (
	"fmt"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// One checked load for explicit reads and every implicit handout. The runtime
// checks storage before interpreting or retaining the slot and returns it owned.
func (nativeEmitter *emitter) checkedElement(
	check *ir.ViewElementCheck,
	array, index string,
	relative bool,
	element ir.Type,
) string {
	nativeEmitter.declarations = append(nativeEmitter.declarations, "#include \"view_unions_untagged.h\"")
	contracts, count := nativeEmitter.viewUntaggedContracts()
	return fmt.Sprintf(
		"adamic_view_element(%s, %d, %d, %s, %s, %t, %d, %s, %s)",
		contracts,
		count,
		check.Contract,
		array,
		index,
		relative,
		element,
		cString(check.View),
		cString(check.ViewType),
	)
}

// A checked read is a pure consumer, as ArrayIndex is (borrow.go's pureKind): adamic_view_element calls no program
// code and frees nothing, and it returns the element retained, so the array is read lent, with no count of its own.
func (nativeEmitter *emitter) viewElement(read ir.ViewElement) string {
	array := nativeEmitter.value(read.Array)
	index := nativeEmitter.value(read.Index)
	element := read.Of
	if read.Contract != 0 {
		element = nativeEmitter.program.ViewContracts[read.Contract-1].Of
	}
	check := &ir.ViewElementCheck{Contract: read.Contract, Where: read.Where, View: read.View, ViewType: read.ViewType}
	snapshot := nativeEmitter.temporary()
	nativeEmitter.line(
		"adamic_view_union_value %s = %s;",
		snapshot,
		nativeEmitter.checkedElement(check, array, index, read.Relative, element),
	)
	value := unslotted(element, snapshot+".payload."+member(element))
	// A maybe is only a number's or a boolean's (ir.Maybe keeps a reference type as it is, `NULL` for
	// undefined), and its contract's Of is that scalar or its maybe, so the runtime retains and boxes
	// nothing and a snapshot owns nothing. A maybe of a reference never reaches here
	// (optional-element.ts), and if one did, its retained count would leak, so it stops the build.
	if read.Of.IsMaybe() {
		if element.IsReference() {
			// Invariant: ir.Maybe keeps a reference type as it is, so a maybe read's contract holds a scalar's maybe.
			panic("native: a checked element read at " + read.Where + " is a maybe, but its contract holds a reference")
		}
		if !element.IsMaybe() {
			value = maybe(read.Of, value)
		}
		return nativeEmitter.snapshot(
			read.Of,
			fmt.Sprintf("(%s.kind == adamic_view_union_undefined ? %s : %s)", snapshot, zero(read.Of), value),
		)
	}
	if read.Of.IsReference() {
		return nativeEmitter.own(read.Of, fmt.Sprintf("(%s)%s", cType(read.Of), value))
	}
	return nativeEmitter.snapshot(read.Of, value)
}
