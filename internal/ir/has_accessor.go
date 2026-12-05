package ir

type HasAccessor struct {
	Object Expression
	Name   string
}

func (HasAccessor) Type() Type { return Boolean }

func (HasAccessor) node() {}
