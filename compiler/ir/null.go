package ir

// Null is distinct in JavaScript; nullable references use a null pointer in C.
type Null struct{ Of Type }

func (null Null) Type() Type {
	if null.Of != 0 {
		return null.Of
	}
	return Object
}

func (Null) node() {}
