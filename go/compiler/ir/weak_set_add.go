package ir

// WeakSetAdd is set.add(Key), which is the set. The set holds the key weakly: an entry is no strong
// write of the key, so it has no write site.
type WeakSetAdd struct {
	Set, Key Expression
	KeyType  Type
}

func (WeakSetAdd) Type() Type { return WeakCollection }

func (WeakSetAdd) node() {}
