package ir

// MapSet is map.set(Key, Value), which is the map.
type MapSet struct {
	Map, Key, Value Expression
	KeyType         Type
	ValueType       Type
	// Site is which write of the program this is, for the cycle finder (lowering keeps the type of
	// what it writes into), or 0 when nothing recorded one.
	Site int
}

func (MapSet) Type() Type { return Map }

func (MapSet) node() {}
