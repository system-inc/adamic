package ir

type JsonDecode struct {
	Text   Expression
	Schema JsonDecodeSchema
}

func (JsonDecode) Type() Type { return Object }

func (JsonDecode) node() {}
