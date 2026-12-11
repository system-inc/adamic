package ir

// BoundClosure snapshots a target, receiver and fixed arguments in the ordinary
// captured cells of Function. It has fresh identity and no canonical cache.
type BoundClosure struct {
	Fixed         int // Number of arguments captured after thisArg, including excess arguments.
	Function      int
	GraphTypes    []int
	ProgramRegion bool
}

func (BoundClosure) Type() Type { return Closure }

func (BoundClosure) node() {}
