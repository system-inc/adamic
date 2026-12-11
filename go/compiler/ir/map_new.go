package ir

// MapNew is new Map(), or new Map([[key, value], ...]) with the pairs written out.
type MapNew struct {
	GraphTypes    []int
	ProgramRegion bool
	Key, Value    Type
	Entries       [][2]Expression

	// Pairs, when it's set, is an array of [key, value] tuples the map is made from instead, each
	// set in order: new Map(pairs), or new Map(otherMap) through its entries.
	Pairs Expression
}

func (MapNew) Type() Type { return Map }

func (MapNew) node() {}
