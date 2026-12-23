package ir

type RegExpNew struct {
	Index, Source, Flags int
	Arguments            []Expression
	Wildcard             bool
}

func (RegExpNew) Type() Type { return Object }

func (RegExpNew) node() {}
