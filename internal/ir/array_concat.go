package ir

// ArrayConcat is array.concat(Others...): a new array of every one's elements, in order. Each of
// Others is an array of the same elements. Element is the new array's element type.
type ArrayConcat struct {
	GraphTypes    []int
	ProgramRegion bool
	Array         Expression
	Others        []Expression
	Element       Type
}

func (ArrayConcat) Type() Type { return Array }

func (ArrayConcat) node() {}
