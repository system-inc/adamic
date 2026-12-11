package ir

// StringIterator retains its string and advances by JavaScript code points.
type StringIterator struct{ Value Expression }

func (StringIterator) Type() Type { return Object }

func (StringIterator) node() {}
