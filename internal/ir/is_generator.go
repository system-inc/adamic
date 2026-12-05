package ir

// IsGenerator is whether the object an iterable view holds is a generator, read from its heap kind,
// never its static type: the view's per-step dispatch (lower/iterable_views.go) steps one only by
// GeneratorNext and GeneratorDone.
type IsGenerator struct{ Value Expression }

func (IsGenerator) Type() Type { return Boolean }

func (IsGenerator) node() {}
