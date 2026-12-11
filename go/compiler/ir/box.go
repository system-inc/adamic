package ir

// Box is Value where a Union goes: a number boxed, a boolean as its box, a reference as itself.
type Box struct{ Value Expression }

func (Box) Type() Type { return Union }

func (Box) node() {}
