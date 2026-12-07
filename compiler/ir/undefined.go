package ir

// Undefined is undefined where a reference goes: an object, an array or a string that may be
// missing (Tree | undefined), held as a null pointer. Of is the reference it stands in for, a
// string where a string | undefined is returned, and an object when it isn't set.
type Undefined struct{ Of Type }

func (undefined Undefined) Type() Type {
	if undefined.Of != 0 {
		return undefined.Of
	}
	return Object
}

func (Undefined) node() {}
