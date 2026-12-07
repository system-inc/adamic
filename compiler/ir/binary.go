package ir

import "fmt"

// Binary is an operator whose operands are already of the types it takes (the checker and
// lowering saw to that): arithmetic on numbers, comparison of numbers, equality of like types,
// bitwise operations on numbers, and && and || on booleans or maybe booleans, which short-circuit.
type Binary struct {
	Operator    Operator
	Left, Right Expression
}

func (binary Binary) Type() Type {
	if (binary.Operator == And || binary.Operator == Or) &&
		binary.Left.Type() == MaybeBoolean &&
		binary.Right.Type() == MaybeBoolean {
		return MaybeBoolean
	}
	switch binary.Operator {
	case Add, Subtract, Multiply, Divide, Remainder, Power, BitAnd, BitOr, BitXor, ShiftLeft, ShiftRight,
		ShiftRightUnsigned:
		return Number
	case Less, LessOrEqual, Greater, GreaterOrEqual, Equal, NotEqual, And, Or:
		return Boolean
	}
	// An operator neither list names would be typed by a guess, and a wrong guess compiles wrong.
	// Invariant: lowering builds a Binary only of the operators the two lists name; Not, Negate, Plus and BitNot
	// are Unary's.
	panic(fmt.Sprintf("ir: a binary operator %d with no type", binary.Operator))
}

func (Binary) node() {}
