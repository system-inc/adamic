package native

import (
	"fmt"

	"github.com/system-inc/adamic/go/compiler/ir"
)

func (nativeEmitter *emitter) libraryLanguageValue(value ir.Expression) string {
	switch value := value.(type) {
	case ir.ObjectKeys:
		return nativeEmitter.own(
			ir.Array,
			fmt.Sprintf("adamic_class_object_keys(%s)", nativeEmitter.value(value.Object)),
		)
	case ir.ClosureSelf:
		return nativeEmitter.own(ir.Closure, "adamic_retain(self)")
	case ir.LibraryGlobal:
		return fmt.Sprintf("(%s)adamic_library_identity(%d)", cType(value.Type()), libraryIdentityIndex(value.Name))
	default:
		// Every other value is one evaluate never hands here, and the panic below names it.
	}
	// Invariant: evaluate (emit_expressions.go) hands this only an ObjectKeys, a ClosureSelf or a LibraryGlobal.
	panic(fmt.Sprintf("native: no library language value for %T", value))
}

func libraryIdentityIndex(name string) int {
	for index, candidate := range []string{"Object", "Array", "String", "Number", "JSON", "Map", "Set"} {
		if candidate == name {
			return index
		}
	}
	// Invariant: lowering's libraryGlobalValue makes a LibraryGlobal only of the seven names above.
	panic("native: unknown library identity " + name)
}
