package ir

// ArraySlice is array.slice(start, end), either argument perhaps left out. Element is the new
// array's element type.
type ArraySlice struct {
	GraphTypes    []int
	ProgramRegion bool
	Array         Expression
	Arguments     []Expression
	Element       Type
}

func (ArraySlice) Type() Type { return Array }

func (ArraySlice) node() {}
