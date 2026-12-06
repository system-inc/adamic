package ir

// ArrayPush is Array.push(Value): it appends and is the new length.
type ArrayPush struct {
	Array   Expression
	Value   Expression
	Element Type
	// Site is which write of the program this is, for the cycle finder (lowering keeps the type of
	// what it writes into), or 0 when nothing recorded one.
	Site int
}

func (ArrayPush) Type() Type { return Number }

func (ArrayPush) node() {}
