package ir

// PromiseValue creates a settled library promise. Reject payloads are Errors.
type PromiseValue struct {
	Value  Expression
	Reject bool
}

func (PromiseValue) Type() Type { return Promise }

func (PromiseValue) node() {}
