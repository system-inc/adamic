package ir

// Length is array.length.
type Length struct {
	Array Expression

	// Optional is array?.length: undefined, a number | undefined, where the array is.
	Optional bool
}

func (length Length) Type() Type {
	if length.Optional {
		return MaybeNumber
	}
	return Number
}

func (Length) node() {}
