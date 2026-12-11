package ir

// Void evaluates Value and yields undefined, fitted to its destination when necessary.
type Void struct {
	Value Expression
	Of    Type
}

func (void Void) Type() Type { return (Undefined{Of: void.Of}).Type() }

func (Void) node() {}
