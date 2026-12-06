package ir

// ArrayPop is array.pop(): the last element, removed, or undefined when there's none (a null
// reference, or a Maybe pair).
type ArrayPop struct {
	Array   Expression
	Element Type
}

func (pop ArrayPop) Type() Type { return Maybe(pop.Element) }

func (ArrayPop) node() {}
