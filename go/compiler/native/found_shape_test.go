package native

import "fmt"

// foundShape is a shape the scanner found, under hostShapeRow's key, with what its C says.
type foundShape struct {
	file, scope, name string
	index, line       int
	host, errorShape  bool
	errorSlots        []string
}

func (shape foundShape) key() string {
	return fmt.Sprintf("%s %s %s[%d]", shape.file, shape.scope, shape.name, shape.index)
}
