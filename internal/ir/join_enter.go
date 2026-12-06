package ir

// JoinEnter is V8's join stack, which String(Array) pushes Array onto before joining its elements:
// false, pushing nothing, when Array is already on it, a join of itself under way, which joins as "".
// Only identity is kept, never a count, since the join's own caller keeps Array alive throughout.
type JoinEnter struct{ Array Expression }

func (JoinEnter) Type() Type { return Boolean }

func (JoinEnter) node() {}
