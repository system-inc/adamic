package ir

type JsonStringify struct {
	Value          Expression
	Schema         *JsonSchema
	Replacer       Expression
	ReplacerSchema *JsonSchema
	Space          Expression
	SpaceSchema    *JsonSchema
}

func (JsonStringify) Type() Type { return String }

func (JsonStringify) node() {}
