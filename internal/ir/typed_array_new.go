package ir

// TypedArrayNew converts Source, a length or number[], to an owned typed array.
type TypedArrayNew struct {
	Of        Type
	Source    Expression
	FromArray bool
}

func (arrayNew TypedArrayNew) Type() Type { return arrayNew.Of }

func (TypedArrayNew) node() {}
