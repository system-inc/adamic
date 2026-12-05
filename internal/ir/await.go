package ir

// Await remains an ordinary expression until normalization exposes its suspension point.
type Await struct {
	Site  int // one-based source site, resolved by lowering only for diagnostics
	Value Expression
	Of    Type
}

func (await Await) Type() Type { return await.Of }

func (Await) node() {}
