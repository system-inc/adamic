package ir

// Unwrap is a Maybe pair the checker has proven present (narrowed), as what it holds. A narrowing
// outlives a call that assigns the variable again (the checker doesn't look inside the call), so
// it's checked, in both backends: undefined there panics.
type Unwrap struct {
	Value  Expression
	Proven bool
}

func (unwrap Unwrap) Type() Type { return unwrap.Value.Type().Present() }

func (Unwrap) node() {}
