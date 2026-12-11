package ir

// DynamicKeyedProperty dispatches a read by runtime shape and name. Reflect marks
// Reflect.get(Object(v), k, v), where the gate proves the target and receiver are the same
// value. The getter is called with that receiver. The descriptor helper transfers an owned
// getter result or retains a borrowed field for the caller. Readonly views keep their syntax guard.
type DynamicKeyedProperty struct {
	Object  Expression
	Key     Expression
	Reflect bool
}

func (DynamicKeyedProperty) Type() Type { return Union }

func (DynamicKeyedProperty) node() {}
