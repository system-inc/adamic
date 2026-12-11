package ir

// WeakOf is Value, a reference, kept weakly: the handle to it, made if it has none yet, or
// undefined when Value is.
type WeakOf struct{ Value Expression }

func (WeakOf) Type() Type { return Weak }

func (WeakOf) node() {}
