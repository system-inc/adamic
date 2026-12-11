package ir

type BooleanConstant struct{ Value bool }

func (BooleanConstant) Type() Type { return Boolean }

func (BooleanConstant) node() {}
