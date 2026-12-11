package native

import (
	"fmt"
	"github.com/system-inc/adamic/go/compiler/ir"
)

func (nativeEmitter *emitter) jsonEncode(expression ir.JsonEncode) string {
	nativeEmitter.declarations = append(nativeEmitter.declarations, `#include "json_encode.h"`)
	schema := nativeEmitter.jsonDataSchema(expression.Schema, true)
	value := nativeEmitter.jsonSlot(expression.Value)
	result := nativeEmitter.own(ir.String, fmt.Sprintf("adamic_json_encode(%s, &%s)", value, schema))
	// Past V8's longest, a RangeError is pending and the result empty, let go with the rest.
	nativeEmitter.checkThrown()
	return result
}
