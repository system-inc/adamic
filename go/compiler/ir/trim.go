package ir

// Trim is string.trim().
type Trim struct{ Value Expression }

func (Trim) Type() Type { return String }

func (Trim) node() {}
