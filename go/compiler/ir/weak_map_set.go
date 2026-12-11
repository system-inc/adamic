package ir

// A WeakMap or a WeakSet is a WeakCollection (runtime/weak_collection.c, adamic.h's adamic_weak_map):
// keyed by each key's weak handle, so an entry holds a count on the handle and none on the key, and
// when the key is freed every entry for it goes. A key is an object, an array, a Map or Set, a
// function or a typed array, never a value a primitive can stand for (lower/library_weak_collections.go).

// WeakMapSet is map.set(Key, Value), which is the map. The entry holds the key's weak handle, never the
// key, and holds the value: Site is the value's write, for the cycle finder, and the key is no strong
// write at all.
type WeakMapSet struct {
	Map, Key, Value Expression
	KeyType         Type
	ValueType       Type
	// Site is which write of the program this is, for the cycle finder (lowering keeps the type of what it
	// writes into), or 0 when nothing recorded one.
	Site int
}

func (WeakMapSet) Type() Type { return WeakCollection }

func (WeakMapSet) node() {}
