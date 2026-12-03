package ir

import (
	"bytes"
	"crypto/sha256"
	"encoding/gob"
	"reflect"
	"testing"
)

// A program with entries in every map is the same bytes every time gob writes it, and reads back as it was: estree's
// and lint's lowered-program products are a function of the program (landable-13b's tree, Oct 11, refused two estree
// products for differing bytes under one key). Mutant: SortedMap without GobEncode (a plain map's random order).
func TestAProgramIsTheSameBytesEveryTimeGobWritesIt(test *testing.T) {
	test.Parallel()
	program := Program{
		ViewContractTypes:      SortedMap[int, ViewContractID]{},
		UninitializedFields:    SortedMap[string, bool]{},
		CheckedFields:          SortedMap[string, bool]{},
		MethodTargets:          SortedMap[int, []int]{},
		StructuralMethodThunks: SortedMap[int, bool]{},
		FunctionTypeTargets:    SortedMap[int, []int]{},
		RestArgumentSlots:      SortedMap[RestArguments, int]{},
	}
	function := Function{OptionalParameters: SortedMap[int, bool]{}}
	for index := range 16 {
		name := string(rune('a' + index))
		program.ViewContractTypes[index] = ViewContractID(index + 1)
		program.UninitializedFields[name], program.CheckedFields[name] = true, index%2 == 0
		program.MethodTargets[index], program.FunctionTypeTargets[index] = []int{index, index + 1}, []int{index}
		program.StructuralMethodThunks[index] = true
		program.RestArgumentSlots[RestArguments{}] = index
		function.OptionalParameters[index] = index%3 == 0
	}
	program.Functions = []Function{function}
	encodings := map[[32]byte]bool{}
	var last []byte
	for range 32 {
		var encoded bytes.Buffer
		if encodeError := gob.NewEncoder(&encoded).Encode(program); encodeError != nil {
			test.Fatal(encodeError)
		}
		encodings[sha256.Sum256(encoded.Bytes())] = true
		last = encoded.Bytes()
	}
	if len(encodings) != 1 {
		test.Fatalf("one program, %d encodings in 32", len(encodings))
	}
	var read Program
	if decodeError := gob.NewDecoder(bytes.NewReader(last)).Decode(&read); decodeError != nil {
		test.Fatal(decodeError)
	}
	if !reflect.DeepEqual(read.MethodTargets, program.MethodTargets) ||
		!reflect.DeepEqual(read.Functions[0].OptionalParameters, function.OptionalParameters) ||
		!reflect.DeepEqual(read.RestArgumentSlots, program.RestArgumentSlots) {
		test.Fatalf("the program read back differs: %+v", read)
	}
}

// A SortedMap reads back nil or not exactly as a plain map does, whether it was nil, empty or held entries, so
// "nil keeps conservative admission" (StructuralMethodThunks) means what it meant before.
func TestASortedMapIsNilWhereAPlainMapIs(test *testing.T) {
	test.Parallel()
	type plain struct{ Field map[int]bool }
	type sorted struct{ Field SortedMap[int, bool] }
	for name, value := range map[string]map[int]bool{"nil": nil, "empty": {}, "held": {1: true}} {
		var plainBytes bytes.Buffer
		var sortedBytes bytes.Buffer
		if encodeError := gob.NewEncoder(&plainBytes).Encode(plain{value}); encodeError != nil {
			test.Fatal(encodeError)
		}
		if encodeError := gob.NewEncoder(&sortedBytes).Encode(sorted{value}); encodeError != nil {
			test.Fatal(encodeError)
		}
		var plainRead plain
		var sortedRead sorted
		if decodeError := gob.NewDecoder(&plainBytes).Decode(&plainRead); decodeError != nil {
			test.Fatal(decodeError)
		}
		if decodeError := gob.NewDecoder(&sortedBytes).Decode(&sortedRead); decodeError != nil {
			test.Fatal(decodeError)
		}
		if (plainRead.Field == nil) != (sortedRead.Field == nil) || len(plainRead.Field) != len(sortedRead.Field) {
			test.Fatalf("%s: a plain map reads back %#v, a SortedMap %#v", name, plainRead.Field, sortedRead.Field)
		}
	}
}

// No map a program holds is a plain one, behind an Expression or a Statement included, so no field added later brings
// gob's random order back. Mutant: one field a plain map again.
func TestEveryMapAProgramHoldsIsSorted(test *testing.T) {
	test.Parallel()
	encoder := reflect.TypeFor[gob.GobEncoder]()
	walkGobTypes(func(kind reflect.Type, at string) {
		if kind.Kind() == reflect.Map && !kind.Implements(encoder) {
			test.Errorf("%s is a plain %s: gob writes it in random order; make it a SortedMap", at, kind)
		}
	})
}
