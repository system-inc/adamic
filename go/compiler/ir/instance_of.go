package ir

// InstanceOf tests nominal identity along a class ancestry chain.
type InstanceOf struct {
	Value Expression
	Class int
	Exact bool
}

func (InstanceOf) Type() Type { return Boolean }

func (InstanceOf) node() {}
