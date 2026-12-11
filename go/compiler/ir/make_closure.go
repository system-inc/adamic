package ir

// MakeClosure makes a closure of a function, capturing the cells of its Environment.
type MakeClosure struct {
	Function      int
	ProgramRegion bool
}

func (MakeClosure) Type() Type { return Closure }

func (MakeClosure) node() {}
