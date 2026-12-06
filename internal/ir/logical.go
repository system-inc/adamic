package ir

// Logical returns an operand, evaluating Right only when Left does not decide the result.
type Logical struct {
	Left, Right Expression
	Of          Type
	KeepTruthy  bool
}

func (logical Logical) Type() Type { return logical.Of }

func (Logical) node() {}
