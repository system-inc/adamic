package ir

// Throws says the bind can throw Node's TypeError: a non-optional one whose receiver holds nothing under
// Name, such as a spread's copy seen as a type declaring the method, reads bind off undefined, as Node
// does, before any fixed argument runs (#8vptg16). An optional one is undefined there instead. Lowering
// counts it as a throw, the flow graph gives it an exception edge, and native throws it where its lookup
// found nothing (emit_expressions.go's boundMethod).
func (method BoundMethod) Throws() bool {
	return !method.Optional
}

// BoundMethod resolves Object.Name once, before evaluating Fixed. Factory
// captures the resolved closure arm, Object and Fixed in ordinary cells.
type BoundMethod struct {
	Object   Expression
	Name     string
	Optional bool
	Fixed    []Expression
	Factory  int
}

func (BoundMethod) Type() Type { return Closure }

func (BoundMethod) node() {}
