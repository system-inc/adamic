package ir

// FunctionLength reads a proven bound closure's runtime source arity, without running program code.
type FunctionLength struct {
	Function Expression
	Optional bool
}

func (length FunctionLength) Type() Type {
	if length.Optional {
		return MaybeNumber
	}
	return Number
}

func (FunctionLength) node() {}
