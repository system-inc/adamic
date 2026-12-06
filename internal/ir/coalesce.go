package ir

// Coalesce is Value ?? Fallback: Value when it's present, and otherwise Fallback, evaluated only
// then. With Panic set instead of Fallback, it's Value ?? panic(Panic).
type Coalesce struct {
	Value    Expression
	Fallback Expression
	Panic    Expression
	Of       Type
}

func (coalesce Coalesce) Type() Type { return coalesce.Of }

func (Coalesce) node() {}
