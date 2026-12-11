package ir

// SetNew is new Set(), or new Set(Values), an array of the elements, each added in order.
type SetNew struct {
	GraphTypes    []int
	ProgramRegion bool
	Element       Type
	Values        Expression
}

func (SetNew) Type() Type { return Map }

func (SetNew) node() {}
