package ir

// WeakMapGet is map.get(Key): the value stored under the key, or undefined for a key the map holds no
// entry for (a null string, or a Maybe pair), as Map's get is. Its values are numbers, booleans or
// strings so far (lower/library_weak_collections.go's weakCollectionAdmitted); a string comes back as the
// map's own, borrowed, and the reader retains it.
type WeakMapGet struct {
	Map, Key  Expression
	KeyType   Type
	ValueType Type
}

func (get WeakMapGet) Type() Type { return Maybe(get.ValueType) }

func (WeakMapGet) node() {}
