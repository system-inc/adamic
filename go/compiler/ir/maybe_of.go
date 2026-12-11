package ir

// MaybeOf is a number or a boolean where Of, its Maybe pair, goes: Value, present, or undefined
// when Value is nil.
type MaybeOf struct {
	Value Expression
	Of    Type
}

func (maybeOf MaybeOf) Type() Type { return maybeOf.Of }

func (MaybeOf) node() {}
