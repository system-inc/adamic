package ir

type MapValues struct {
	GraphTypes    []int
	ProgramRegion bool
	Map           Expression
	Value         Type
}

func (MapValues) Type() Type { return Array }

func (MapValues) node() {}
