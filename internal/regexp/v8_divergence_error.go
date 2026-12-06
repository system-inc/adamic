package regexp

import "fmt"

// V8DivergenceError is a backend compatibility refusal, not an ECMAScript
// SyntaxError. Keep parsing and reference bytecode available for diagnosis.
type V8DivergenceError struct {
	Behavior string
	Section  string
}

func (divergenceError *V8DivergenceError) Error() string {
	return fmt.Sprintf(
		"RegExp refused: V8 %s departs from ECMA-262 %s; native and JavaScript must agree",
		divergenceError.Behavior,
		divergenceError.Section,
	)
}
