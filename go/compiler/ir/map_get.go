package ir

// MapGet is map.get(Key): the value, or undefined (a null reference, or a Maybe pair).
type MapGet struct {
	Map, Key  Expression
	KeyType   Type
	ValueType Type
}

func (get MapGet) Type() Type { return Maybe(get.ValueType) }

func (MapGet) node() {}
