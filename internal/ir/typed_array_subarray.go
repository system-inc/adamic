package ir

// TypedArraySubarray makes an owned view sharing the receiver's buffer.
type TypedArraySubarray struct {
	Array     Expression
	Arguments []Expression
}

func (subarray TypedArraySubarray) Type() Type { return subarray.Array.Type() }

func (TypedArraySubarray) node() {}
