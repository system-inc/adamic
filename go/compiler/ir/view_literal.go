package ir

// Literal constraints are metadata, not emitted constant-pool expressions. An
// unused field contract must not introduce an unused C string declaration.
type ViewLiteral struct {
	Of      Type
	String  string
	Number  float64
	Boolean bool
}

// GobEncode writes the literal's fields as gob would and Number's bits beside them.
func (literal ViewLiteral) GobEncode() ([]byte, error) {
	return encodeFloatBits(viewLiteralFields(literal), literal.Number)
}

// GobDecode reads what GobEncode wrote.
func (literal *ViewLiteral) GobDecode(data []byte) error {
	return decodeFloatBits(data, (*viewLiteralFields)(literal), &literal.Number)
}
