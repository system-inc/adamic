package fresh

import (
	"fmt"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// Lowering admits numeric bytes and immutable strings only. These operations
// cannot capture a user reference or call user code. Hash.update returns its
// receiver, so preserve that alias instead of treating it as a fresh hash.
func (analysis *analysis) nodeBufferCall(call ir.NodeBufferCall) value {
	switch call.Function {
	case "buffer_from", "buffer_copy", "buffer_alloc_unsafe", "buffer_string", "buffer_index_of", "buffer_set",
		"hash_new", "hash_update", "hash_digest":
		var receiver value
		for index, argument := range call.Arguments {
			held := analysis.value(argument)
			if index == 0 {
				receiver = held
			}
		}
		switch call.Function {
		case "buffer_from", "buffer_copy", "buffer_alloc_unsafe", "hash_new":
			return analysis.fresh(anyField, value{})
		case "hash_update":
			return receiver
		}
		return value{}
	default:
		analysis.unknown(fmt.Sprintf("%T", call))
		return analysis.call(analysis.operands(call), call.Type())
	}
}
