package regexp

import "fmt"

// SyntaxError is an ECMAScript early error. Offset is a byte offset in Pattern.
type SyntaxError struct {
	Offset  int
	Message string
}

func (syntaxError *SyntaxError) Error() string {
	return fmt.Sprintf("regexp: %s at byte %d", syntaxError.Message, syntaxError.Offset)
}
