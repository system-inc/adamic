package ir

// ToFixed is Value.toFixed(Digits).
type ToFixed struct{ Value, Digits Expression }

func (ToFixed) Type() Type { return String }

func (ToFixed) node() {}

// MayThrow reports whether toFixed's digits can be out of 0 to 100: unless they're a constant within.
func (call ToFixed) MayThrow() bool {
	return !ConstantWithin(call.Digits, 0, 100)
}
