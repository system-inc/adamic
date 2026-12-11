package ir

type IsNull struct {
	Value       Expression
	AlwaysFalse bool
}

func (IsNull) Type() Type { return Boolean }

func (IsNull) node() {}
