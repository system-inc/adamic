package ir

// MapHas is map.has(Key), and MapDelete map.delete(Key).
type MapHas struct {
	Map, Key Expression
	KeyType  Type
}

func (MapHas) Type() Type { return Boolean }

func (MapHas) node() {}
