package ir

// MapKeys and MapValues are [...map.keys()] and [...map.values()]: new arrays, in insertion order.
type MapKeys struct {
	GraphTypes    []int
	ProgramRegion bool
	Map           Expression
	Key           Type
}

func (MapKeys) Type() Type { return Array }

func (MapKeys) node() {}
