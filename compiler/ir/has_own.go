package ir

// HasOwn is object.hasOwnProperty(Key): whether one of the object's own fields has that name.
// The method lives on Object's prototype, which a shape does not store, so it is not a read of a
// field named hasOwnProperty.
type HasOwn struct {
	Object Expression
	Key    Expression
}

func (HasOwn) Type() Type { return Boolean }

func (HasOwn) node() {}
