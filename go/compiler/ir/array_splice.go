package ir

// ArraySplice is array.splice(Start, Count, ...Items): Count perhaps left out (everything after
// Start), and what's removed, a new array.
type ArraySplice struct {
	GraphTypes          []int
	ProgramRegion       bool
	Array, Start, Count Expression
	Items               []Expression
	Element             Type
	// Site is which write of the program this is, for the cycle finder (lowering keeps the type of
	// what it writes into), or 0 when nothing recorded one.
	Site int
}

func (ArraySplice) Type() Type { return Array }

func (ArraySplice) node() {}
