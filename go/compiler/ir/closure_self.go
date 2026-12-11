package ir

// ClosureSelf is a named function expression's immutable inner name, bound to the current
// closure without capturing a cell that would make a reference cycle.
type ClosureSelf struct{}

func (ClosureSelf) Type() Type { return Closure }

func (ClosureSelf) node() {}
