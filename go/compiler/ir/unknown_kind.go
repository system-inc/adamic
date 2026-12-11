package ir

// UnknownKind is what String(Value) needs to know of an unknown to dispatch it (lower/to_primitive.go):
// one of the UnknownKind numbers below, numbered once here for lowering and both backends. It reads
// only the value's own tags, and never calls.
type UnknownKind struct{ Value Expression }

func (UnknownKind) Type() Type { return Number }

func (UnknownKind) node() {}
