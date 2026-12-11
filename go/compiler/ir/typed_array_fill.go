package ir

// TypedArrayFill mutates the receiver and returns it. Arguments preserve omissions.
type TypedArrayFill struct {
	Array     Expression
	Arguments []Expression
}

func (fill TypedArrayFill) Type() Type { return fill.Array.Type() }

func (TypedArrayFill) node() {}
