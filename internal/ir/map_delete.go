package ir

type MapDelete struct {
	Map, Key Expression
	KeyType  Type
}

func (MapDelete) Type() Type { return Boolean }

func (MapDelete) node() {}
