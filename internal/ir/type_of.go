package ir

// TypeOf is typeof Value: "number", "string", "boolean", "undefined", "object" or "function".
type TypeOf struct {
	Value Expression
	// Null says a present value's `NULL` pointer is null. An absent lookup slot is still undefined.
	Null bool
}

func (TypeOf) Type() Type { return String }

func (TypeOf) node() {}
