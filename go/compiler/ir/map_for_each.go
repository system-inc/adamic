package ir

// MapForEach is map.forEach(Callback), called with each value, its key and the map, and
// set.forEach(Callback) (Set), with each element twice and the set, in insertion order and live as
// for...of is. Returns is what the callback returns, 0 for nothing; forEach itself is void.
type MapForEach struct {
	CallbackType  int
	Map, Callback Expression
	Key, Value    Type
	Set           bool
	Returns       Type
}

func (MapForEach) Type() Type { return 0 }

func (MapForEach) node() {}
