package ir

import "encoding/json"

type JsonDecodeNode struct {
	Kind              string            `json:"kind"`
	Of                Type              `json:"of"`
	Expected          string            `json:"expected"`
	Literal           string            `json:"-"`
	LiteralUnits      []uint16          `json:"literalUnits,omitempty"`
	NumberText        string            `json:"numberText,omitempty"`
	Number            float64           `json:"-"`
	Boolean           bool              `json:"boolean,omitempty"`
	Children          []int             `json:"children,omitempty"`
	Fields            []JsonDecodeField `json:"fields"`
	DiscriminantUnits []uint16          `json:"discriminantUnits,omitempty"`
	Discriminant      string            `json:"discriminant,omitempty"`
}

// Every descriptor has a fields array. Empty tuples and objects use [], never null or omission.
func (node JsonDecodeNode) MarshalJSON() ([]byte, error) {
	type descriptor JsonDecodeNode
	value := descriptor(node)
	if value.Fields == nil {
		value.Fields = []JsonDecodeField{}
	}
	return json.Marshal(value)
}

// GobEncode writes the node's fields as gob would and Number's bits beside them.
func (node JsonDecodeNode) GobEncode() ([]byte, error) {
	return encodeFloatBits(jsonDecodeNodeFields(node), node.Number)
}

// GobDecode reads what GobEncode wrote.
func (node *JsonDecodeNode) GobDecode(data []byte) error {
	return decodeFloatBits(data, (*jsonDecodeNodeFields)(node), &node.Number)
}
