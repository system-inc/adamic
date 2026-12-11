package native

import (
	"fmt"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// maybe is a Maybe pair (number | undefined, boolean | undefined) as a C expression: present, holding
// value, or missing when value is "".
func maybe(of ir.Type, value string) string {
	if value == "" {
		return zero(of)
	}
	return fmt.Sprintf("((%s){true, %s})", cType(of), value)
}

// maybeSlot is the Maybe pair for an element's slot that may be `NULL` (missing), holding a value of
// the element's type: a number or a boolean, or number | undefined, packed.
func maybeSlot(element ir.Type, slot string) string {
	of := ir.Maybe(element)
	held := slot + "->" + member(element)
	if element == ir.MaybeNumber {
		held = unslotted(element, held)
	} else {
		held = maybe(of, held)
	}
	return fmt.Sprintf("%s == NULL ? %s : %s", slot, zero(of), held)
}

// pairEquality is === or !== on two Maybe pairs of one type.
func pairEquality(operator ir.Operator, pair ir.Type, left string, right string) string {
	function := "adamic_maybe_number_equal"
	if pair == ir.MaybeBoolean {
		function = "adamic_maybe_boolean_equal"
	}
	if operator == ir.NotEqual {
		return fmt.Sprintf("(!%s(%s, %s))", function, left, right)
	}
	return fmt.Sprintf("%s(%s, %s)", function, left, right)
}
