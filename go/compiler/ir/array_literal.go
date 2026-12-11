package ir

// ArrayLiteral makes an array. Where Spread is set, the element at that position is an array of the
// same elements, spread into this one at that point in the evaluation, as JavaScript does.
type ArrayLiteral struct {
	ProgramRegion bool
	GraphTypes    []int

	Element  Type
	Elements []Expression
	Spread   []bool
	// Metadata is fixed inline storage; absent fields are not own properties.
	Metadata []Field
}

func (ArrayLiteral) Type() Type { return Array }

func (ArrayLiteral) node() {}
