package ir

// WeakCollectionNew is new WeakMap() or new WeakSet(), with no entries. Set says it's a WeakSet, which
// keeps no values; Key and Value are the representations its keys and values are held as, Value 0
// for a WeakSet.
type WeakCollectionNew struct {
	Key, Value Type
	Set        bool
}

func (WeakCollectionNew) Type() Type { return WeakCollection }

func (WeakCollectionNew) node() {}
