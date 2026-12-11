package javascript

import "github.com/system-inc/adamic/go/compiler/ir"

func (javascriptEmitter *emitter) jsonEncode(expression ir.JsonEncode) string {
	return "encodeJson(" +
		javascriptEmitter.value(expression.Value) +
		", " +
		javascriptEmitter.jsonDescriptor(expression.Schema) +
		")"
}
