package ir

// SetAdd is set.add(Value), which is the set. An element it already has keeps its place. has,
// delete and size are a Map's (MapHas, MapDelete, MapSize).
type SetAdd struct {
	Set, Value Expression
	Element    Type
	// Site is which write of the program this is, for the cycle finder (lowering keeps the type of
	// what it writes into), or 0 when nothing recorded one.
	Site int
}

func (SetAdd) Type() Type { return Map }

func (SetAdd) node() {}
