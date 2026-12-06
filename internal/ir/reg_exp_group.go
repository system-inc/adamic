package ir

// RegExpGroup reads a declared named-group dictionary; absent keys are undefined.
type RegExpGroup struct {
	Object   Expression
	Name     string
	Of       Type
	Optional bool
}

func (group RegExpGroup) Type() Type { return group.Of }

func (RegExpGroup) node() {}
