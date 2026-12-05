package ir

type StringConstant struct{ Index int }

func (StringConstant) Type() Type { return String }

func (StringConstant) node() {}
