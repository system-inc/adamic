package ir

// RegExpProperty reads result-array metadata, preserving optional access.
type RegExpProperty struct {
	Array    Expression
	Name     string
	Of       Type
	Optional bool
}

func (property RegExpProperty) Type() Type {
	if property.Optional {
		return Maybe(property.Of)
	}
	return property.Of
}

func (RegExpProperty) node() {}
