package ir

// TypedArraySet copies a same-kind source into the receiver, safely across overlap.
type TypedArraySet struct {
	Array     Expression
	Arguments []Expression
}

func (TypedArraySet) Type() Type { return 0 }

func (TypedArraySet) node() {}
