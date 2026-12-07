package ir

// TypedArraySort orders the receiver numerically in place and returns it.
type TypedArraySort struct {
	Array Expression
}

func (arraySort TypedArraySort) Type() Type { return arraySort.Array.Type() }

func (TypedArraySort) node() {}
