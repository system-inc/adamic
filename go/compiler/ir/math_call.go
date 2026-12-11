package ir

// MathCall is Math.<Function>(...), on numbers.
type MathCall struct {
	Function  string
	Arguments []Expression

	// Spread, when set, is the arguments instead, as an array of numbers: Math.max(...values).
	Spread Expression
}

func (MathCall) Type() Type { return Number }

func (MathCall) node() {}
