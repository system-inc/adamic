package ir

// ArrayFill is array.fill(Value, Start, End), Start and End perhaps nil (left out); in place, and
// the array. With Array nil, it's new Array(Length).fill(Value): a new array, every element Value.
type ArrayFill struct {
	GraphTypes                       []int
	ProgramRegion                    bool
	Array, Length, Value, Start, End Expression
	Element                          Type
	// Site is which write of the program this is, for the cycle finder (lowering keeps the type of
	// what it writes into), or 0 when nothing recorded one.
	Site int
}

func (ArrayFill) Type() Type { return Array }

func (ArrayFill) node() {}
