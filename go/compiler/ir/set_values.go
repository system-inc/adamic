package ir

// SetValues is [...set]: a new array of its elements, in order.
type SetValues struct {
	GraphTypes    []int
	ProgramRegion bool
	Set           Expression
	Element       Type
}

func (SetValues) Type() Type { return Array }

func (SetValues) node() {}
