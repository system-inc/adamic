package ir

// Unary is -, +, ! and ~ on its operand.
type Unary struct {
	Operator Operator
	Operand  Expression
}

func (unary Unary) Type() Type {
	if unary.Operator == Not {
		return Boolean
	}
	return Number
}

func (Unary) node() {}
