package ir

import "strings"

// Throws distinguishes JavaScript's catchable failed read from an Adamic type invariant panic.
// Defined messages for reads carry the same TypeError prefix as Node's uncaught error text.
func (defined Defined) Throws() bool {
	return strings.HasPrefix(defined.Message, "TypeError: ")
}

// Defined is a reference the checker narrowed undefined out of, checked for the same reason as
// Unwrap: undefined there panics with Message. Where the value is about to be read through a
// property, Message is the TypeError JavaScript throws there, so the check is what Node does.
type Defined struct {
	Null    bool
	Value   Expression
	Message string
}

func (defined Defined) Type() Type { return defined.Value.Type() }

func (Defined) node() {}
