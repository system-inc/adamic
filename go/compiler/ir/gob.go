package ir

import (
	"bytes"
	"encoding/gob"
	"fmt"
	"math"
	"sync"
)

// A program gob writes reads back as the program it was, so the C emitted from a fresh decode is the C emitted from
// the lowering. Three things gob does on its own would break that, and this file keeps each from reaching the IR:
//
// gob knows a value behind an Expression or a Statement only by a registered name, which RegisterGob gives every
// concrete type the package declares (gob_types_generated.go, kept current from the source by
// TestGobRegistersEveryInterfaceType).
//
// gob omits a struct's zero fields, and -0 == 0, so a -0 it reads back as +0, which the native backend prints apart
// (emit_values.go). Every type holding a float writes the float's IEEE bits instead, so -0 and every NaN's payload come
// back exactly.
//
// gob skips unexported fields. A type whose unexported field matters after a decode writes it itself (GeneratedType's
// identity); the rest are caches their readers rebuild when nil. TestEveryTypeAProgramHoldsGobsExactly holds both.

var registerGob sync.Once

// RegisterGob registers every type that can sit behind an Expression or a Statement, under the name gob.Register gives
// it, so any process that writes or reads a program can do either. It is safe to call any number of times.
func RegisterGob() {
	registerGob.Do(func() {
		for _, value := range gobTypes {
			gob.Register(value)
		}
	})
}

// Each float-holding type's fields, as a conversion that leaves its methods behind, so its GobEncode doesn't call
// itself.
type (
	counterGuardFields   CounterGuard
	viewLiteralFields    ViewLiteral
	jsonDecodeNodeFields JsonDecodeNode
)

// floatBits is a struct's fields, as gob writes them, with its floats' IEEE bits beside them. gob writes every element
// of a slice, zero or not, so Bits keeps a -0 the Fields copy drops.
type floatBits[Fields any] struct {
	Fields Fields
	Bits   []uint64
}

func encodeFloatBits[Fields any](fields Fields, floats ...float64) ([]byte, error) {
	bits := make([]uint64, len(floats))
	for index, float := range floats {
		bits[index] = math.Float64bits(float)
	}
	var encoded bytes.Buffer
	encodeError := gob.NewEncoder(&encoded).Encode(floatBits[Fields]{fields, bits})
	return encoded.Bytes(), encodeError
}

// decodeFloatBits reads the fields, then sets each float from its bits, in the order encodeFloatBits was given them.
//
// Mutates: fields the GobDecode receiver it's handed, which gob gives a decoder to fill, as Decode fills its argument.
func decodeFloatBits[Fields any](data []byte, fields *Fields, floats ...*float64) error {
	var decoded floatBits[Fields]
	if decodeError := gob.NewDecoder(bytes.NewReader(data)).Decode(&decoded); decodeError != nil {
		return decodeError
	}
	if len(decoded.Bits) != len(floats) {
		return fmt.Errorf("ir: %T holds %d floats, read %d", decoded.Fields, len(floats), len(decoded.Bits))
	}
	*fields = decoded.Fields
	for index, float := range floats {
		*float = math.Float64frombits(decoded.Bits[index])
	}
	return nil
}

// generatedTypeWire is a GeneratedType with its identity as the identity's kind, zero for none.
type generatedTypeWire struct {
	Name     string
	Identity int
}
