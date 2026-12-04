package ir

// JsonNull occurs only inside stringify's input, until null has a general representation.
type JsonNull struct{}

func (JsonNull) Type() Type { return Object }

func (JsonNull) node() {}
