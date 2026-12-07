package ir

// StringFromCodes is String.fromCharCode(...Codes), or String.fromCodePoint when CodePoints is
// set: a string of the UTF-16 units, or of the code points, the numbers name.
type StringFromCodes struct {
	Codes      []Expression
	CodePoints bool

	// Spread, when set, is the codes instead, as an array of numbers: fromCharCode(...codes).
	Spread Expression
}

func (StringFromCodes) Type() Type { return String }

func (StringFromCodes) node() {}
