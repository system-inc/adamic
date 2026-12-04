package ir

type JSONStringify struct {
	Value          Expression
	Schema         *JSONSchema
	Replacer       Expression
	ReplacerSchema *JSONSchema
	Space          Expression
	SpaceSchema    *JSONSchema
}

func (JSONStringify) Type() Type { return String }

func (JSONStringify) node() {}
