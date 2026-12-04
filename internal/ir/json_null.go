package ir

// JSONNull occurs only inside stringify's input, until null has a general representation.
type JSONNull struct{}

func (JSONNull) Type() Type { return Object }

func (JSONNull) node() {}
