package ir

// Yield hands its value to the generator's consumer and suspends the body until the next
// GeneratorNext. It appears only as Evaluate{Yield}, a statement: a yield used as a value is not yet
// built, since what next(x) sends in is not modeled (#qk8rztp S5).
type Yield struct {
	Site  int // one-based source site, resolved by lowering only for diagnostics
	Value Expression
}

func (Yield) Type() Type { return 0 }

func (Yield) node() {}
