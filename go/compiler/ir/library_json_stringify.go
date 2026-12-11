package ir

// JsonSchema describes only values whose complete JSON behavior lowering proved. A literal's
// fields are complete; an ordinary structural object type does not establish that fact.
type JsonSchema struct {
	Kind    string
	Element *JsonSchema
	Fields  []JsonField
}
type JsonField struct {
	Name   int
	Slot   int
	Schema *JsonSchema
}
