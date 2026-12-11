package ir

// OwnFunction is whether Object, an object UnknownKind called UnknownObject, has an own property
// Name holding a function, as ToPrimitive asks of toString and valueOf before it calls one. A
// property that's there and holds anything else isn't one, as ToPrimitive skips it.
type OwnFunction struct {
	Object Expression
	Name   string
}

func (OwnFunction) Type() Type { return Boolean }

func (OwnFunction) node() {}
