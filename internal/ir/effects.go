package ir

// Effects permits a statement's effects inside a value expression.
type Effects struct {
	Body   []Statement
	Result Expression
}

func (effects Effects) Type() Type { return effects.Result.Type() }

func (Effects) node() {}
