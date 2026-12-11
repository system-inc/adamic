package main

import "encoding/json"

// programs is the compile half's object of programs, kept in its order: a Go map would write them sorted, and a
// program's place in the file would move whenever one was added.
type programs []namedProgram

// lookup is the named program, and whether there is one.
func (list programs) lookup(name string) (program, bool) {
	for _, entry := range list {
		if entry.Name == name {
			return entry.Program, true
		}
	}
	return program{}, false
}

// MarshalJSON writes the programs as one object, keyed by name in their order.
func (list programs) MarshalJSON() ([]byte, error) {
	return orderedObject(len(list), func(index int) (string, program) { return list[index].Name, list[index].Program })
}

// UnmarshalJSON reads the object of programs in the order it holds them (readOrderedObject).
func (list *programs) UnmarshalJSON(data []byte) error {
	read := programs{}
	readOrderedObjectError := readOrderedObject(data, func(name string, decoder *json.Decoder) error {
		var value program
		if decodeError := decoder.Decode(&value); decodeError != nil {
			return decodeError
		}
		read = append(read, namedProgram{Name: name, Program: value})
		return nil
	})
	if readOrderedObjectError != nil {
		return readOrderedObjectError
	}
	*list = read
	return nil
}
