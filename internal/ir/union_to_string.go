package ir

// UnionToString is String(Value) for a Union whose members are numbers, booleans, strings and
// undefined, each written as String() writes it.
type UnionToString struct{ Value Expression }

func (UnionToString) Type() Type { return String }

func (UnionToString) node() {}
