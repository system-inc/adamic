package ir

// NumberToString is String(value), as a template literal and string + number write it.
type NumberToString struct{ Value Expression }

func (NumberToString) Type() Type { return String }

func (NumberToString) node() {}
