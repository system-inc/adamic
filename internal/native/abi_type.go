package native

import "github.com/system-inc/adamic/internal/ir"

// ABIType is the version 1 schema. Fields remain in declaration order.
type ABIType struct {
	Kind   string     `json:"kind"`
	Fields []ABIField `json:"fields,omitempty"`
}

func (abiType ABIType) representation() ir.Type {
	switch abiType.Kind {
	case "number":
		return ir.Number
	case "boolean":
		return ir.Boolean
	case "string":
		return ir.String
	case "number[]", "string[]":
		return ir.Array
	case "record":
		return ir.Object
	}
	return 0
}
