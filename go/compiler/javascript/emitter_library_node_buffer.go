package javascript

import (
	"fmt"
	"github.com/system-inc/adamic/go/compiler/ir"
)

func (javascriptEmitter *emitter) nodeBufferCall(call ir.NodeBufferCall) string {
	// Index for index with lower's nodeBufferEncoding; "ascii" reaches only toString.
	encoding := []string{"utf8", "utf16le", "base64", "hex", "ascii"}[call.Encoding]
	arguments := make([]string, len(call.Arguments))
	for index, argument := range call.Arguments {
		arguments[index] = javascriptEmitter.value(argument)
	}
	switch call.Function {
	case "buffer_from":
		return "Buffer.from(" + arguments[0] + ", " + quote(encoding) + ")"
	case "buffer_set":
		return "(" + arguments[0] + "[" + arguments[1] + "] = " + arguments[2] + ")"
	case "buffer_copy":
		return "Buffer.from(" + arguments[0] + ")"
	case "buffer_alloc_unsafe":
		return "Buffer.allocUnsafe(" + arguments[0] + ")"
	case "buffer_string":
		return fmt.Sprintf("(%s).toString(%s, %s, %s)", arguments[0], quote(encoding), arguments[1], arguments[2])
	case "buffer_index_of":
		// An absent byteOffset is passed as undefined, which Node reads as its default, as it reads an
		// explicit one.
		offset := "undefined"
		if len(arguments) > 2 {
			offset = arguments[2]
		}
		return "(" + arguments[0] + ").indexOf(" + arguments[1] + ", " + offset + ")"
	case "hash_new":
		return "adamicNodeCreateHash('sha256')"
	case "hash_update":
		return "(" + arguments[0] + ").update(" + arguments[1] + ", " + quote(encoding) + ")"
	case "hash_digest":
		return "(" + arguments[0] + ").digest('hex')"
	}
	// Invariant: lowering names a Buffer or hash operation only from the set above (lower's library_node_buffer.go).
	panic("javascript: unknown Buffer/crypto host operation")
}
