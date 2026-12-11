package ir

// JsonEncode writes the declared data graph, never the value's hidden runtime fields.
type JsonEncode struct {
	Value  Expression
	Schema JsonDecodeSchema
}

func (JsonEncode) Type() Type { return String }

func (JsonEncode) node() {}
