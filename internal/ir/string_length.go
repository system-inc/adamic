package ir

// StringLength is string.length, in UTF-16 code units.
type StringLength struct {
	Value Expression

	// Optional is text?.length: undefined, a number | undefined, where the string is.
	Optional bool
}

func (length StringLength) Type() Type {
	if length.Optional {
		return MaybeNumber
	}
	return Number
}

func (StringLength) node() {}
