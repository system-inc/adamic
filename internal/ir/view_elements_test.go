package ir

import (
	"bytes"
	"encoding/gob"
	"reflect"
	"testing"
)

func TestViewElementGobRoundTrip(test *testing.T) {
	test.Parallel()
	RegisterGob()
	want := ViewElement{
		Array:    Read{Local: 3, Of: Array},
		Index:    NumberConstant{Value: -1},
		Relative: true,
		Contract: 7,
		Where:    "kids[0]",
		ViewType: "Node",
		Of:       Object,
		Element:  Object,
		Optional: true,
	}
	var source Expression = want
	var encoded bytes.Buffer
	if encodeError := gob.NewEncoder(&encoded).Encode(&source); encodeError != nil {
		test.Fatal(encodeError)
	}
	var got Expression
	if decodeError := gob.NewDecoder(&encoded).Decode(&got); decodeError != nil {
		test.Fatal(decodeError)
	}
	if !reflect.DeepEqual(got, source) || got.Type() != Object {
		test.Fatalf("element check lost its operand or contract: %#v", got)
	}
}
