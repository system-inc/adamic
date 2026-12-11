package ir

// MaybeToString is String(Value) for a Maybe pair: what it holds, written as String() writes it,
// or "undefined".
type MaybeToString struct{ Value Expression }

func (MaybeToString) Type() Type { return String }

func (MaybeToString) node() {}
