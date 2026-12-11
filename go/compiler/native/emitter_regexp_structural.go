package native

import (
	"fmt"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// Presence asks whether a callable is there without materializing a prototype function.
// Own fields keep the ordinary readiness check, and the receiver is evaluated once.
func (nativeEmitter *emitter) optionalFunctionPresence(value ir.Expression) (string, bool) {
	if !nativeEmitter.program.RegExpServedView {
		return "", false
	}
	property, ok := value.(ir.Property)
	if !ok || property.Of != ir.Closure || !property.Absent || property.View != "" {
		return "", false
	}
	object := nativeEmitter.value(property.Object)
	readiness := "NULL"
	if property.Readiness != "" {
		readiness = cString(property.Readiness)
	}
	return nativeEmitter.snapshot(ir.Boolean, fmt.Sprintf(
		"adamic_object_optional_function_present(%s, %s, &%s, %s)",
		object,
		cString(property.Name),
		nativeEmitter.cache(),
		readiness,
	)), true
}
