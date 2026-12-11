package ir

// BooleanToString is String(value): "true" or "false".
type BooleanToString struct{ Value Expression }

func (BooleanToString) Type() Type { return String }

func (BooleanToString) node() {}
