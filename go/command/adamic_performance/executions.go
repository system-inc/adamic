package main

import "encoding/json"

// executions is the execute half's object of programs, kept in its order as programs is.
type executions []namedExecution

// lookup is the named program's execution, and whether there is one.
func (list executions) lookup(name string) (execution, bool) {
	for _, entry := range list {
		if entry.Name == name {
			return entry.Execution, true
		}
	}
	return execution{}, false
}

// MarshalJSON writes the executions as one object, keyed by name in their order.
func (list executions) MarshalJSON() ([]byte, error) {
	return orderedObject(
		len(list),
		func(index int) (string, execution) { return list[index].Name, list[index].Execution },
	)
}

// UnmarshalJSON reads the object of executions in the order it holds them (readOrderedObject).
func (list *executions) UnmarshalJSON(data []byte) error {
	read := executions{}
	readOrderedObjectError := readOrderedObject(data, func(name string, decoder *json.Decoder) error {
		var value execution
		if decodeError := decoder.Decode(&value); decodeError != nil {
			return decodeError
		}
		read = append(read, namedExecution{Name: name, Execution: value})
		return nil
	})
	if readOrderedObjectError != nil {
		return readOrderedObjectError
	}
	*list = read
	return nil
}
