package javascript

import "github.com/system-inc/adamic/internal/ir"

func (javascriptEmitter *emitter) jsonEncode(expression ir.JsonEncode) string {
	return "encodeJson(" +
		javascriptEmitter.value(expression.Value) +
		", " +
		javascriptEmitter.jsonDescriptor(expression.Schema) +
		")"
}
