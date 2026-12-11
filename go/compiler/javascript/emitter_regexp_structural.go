package javascript

import (
	"fmt"

	"github.com/system-inc/adamic/go/compiler/ir"
)

func (javascriptEmitter *emitter) objectFieldRead(expression ir.Property) string {
	if expression.MethodTruthiness {
		read := "adamicMethodSlot(receiver, " + quote(expression.Name) + ")"
		if expression.Optional {
			read = "receiver != null && " + read
		}
		return "((receiver) => Boolean(" + read + "))(" + javascriptEmitter.value(expression.Object) + ")"
	}
	if expression.SlotDefined {
		return "((receiver) => adamicMethodSlot(receiver, " +
			quote(expression.Name) +
			") !== undefined)(" +
			javascriptEmitter.value(expression.Object) +
			")"
	}
	if expression.Unset && expression.View != "" {
		return fmt.Sprintf(
			"adamicPlaceholderViewField(%s, %s, %s, %d, %s, [%s], %t, %t)",
			javascriptEmitter.value(expression.Object),
			quote(expression.Name),
			quote(expression.View),
			expression.UnsetType,
			quote(expression.ViewType),
			javascriptEmitter.values(expression.ViewAllowed),
			expression.Optional,
			expression.Absent,
		)
	}
	if expression.View != "" {
		return javascriptEmitter.checkedViewField(expression)
	}
	if expression.Readiness != "" {
		return fmt.Sprintf(
			"adamicReadField(%s, %s, %s, %t, %t)",
			javascriptEmitter.value(expression.Object),
			quote(expression.Name),
			quote(expression.Readiness),
			expression.Optional,
			expression.Absent,
		)
	}
	if expression.Optional {
		return javascriptEmitter.value(expression.Object) + "?.[" + quote(expression.Name) + "]"
	}
	return javascriptEmitter.value(expression.Object) + "[" + quote(expression.Name) + "]"
}
