package ir

type WeakCollectionDelete struct {
	Collection, Key Expression
	KeyType         Type
}

func (WeakCollectionDelete) Type() Type { return Boolean }

func (WeakCollectionDelete) node() {}
