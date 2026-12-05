package ir

// IsUndefined is Value === undefined, for a reference that may be missing.
type IsUndefined struct{ Value Expression }

func (IsUndefined) Type() Type { return Boolean }

func (IsUndefined) node() {}
