package ir

// WeakCollectionHas is has(Key) on a WeakMap or a WeakSet, and WeakCollectionDelete delete(Key), each
// false for a key the collection holds no entry for, as one it never saw is.
type WeakCollectionHas struct {
	Collection, Key Expression
	KeyType         Type
}

func (WeakCollectionHas) Type() Type { return Boolean }

func (WeakCollectionHas) node() {}
