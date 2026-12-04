package ir

type JSONDecode struct {
	Text   Expression
	Schema JSONDecodeSchema
}

func (JSONDecode) Type() Type { return Object }

func (JSONDecode) node() {}
