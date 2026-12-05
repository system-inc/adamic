package ir

// RegExpCall covers both RegExp and String methods. Value is evaluated first.
type RegExpCall struct {
	Value       Expression
	Arguments   []Expression
	Method      string
	Returns     Type
	Replacement *RegExpReplacement
}

func (call RegExpCall) Type() Type { return call.Returns }

func (RegExpCall) node() {}
