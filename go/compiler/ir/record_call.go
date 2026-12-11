package ir

// RecordCall operates on own string data entries. Arguments are evaluated in order.
// Element is the representation stored in each slot; Returns includes missing reads.
// "defineHidden" is Object.defineProperty(record, key, { enumerable: false, writable: false, value })
// with record, key and value its arguments: it returns false, storing nothing, when the key is hidden
// already, for the caller to throw. "forInKeys" is the own-key list a for...in iterates, the keys
// "keys" (Object.keys) gives in the same order, but only ever a ForOf's iterable and only read: natively
// it may be the one list the record keeps for every loop over it, so it's never a fresh array.
type RecordCall struct {
	// ElementNullish is the semantic null-pointer tag for an entries tuple value.
	ElementNullish Type
	Method         string
	Arguments      []Expression
	Element        Type
	Returns        Type
	Site           int
	// GraphTypes plans the new array "values" and "entries" make, as an ArraySlice's plans its own:
	// graphFlows marks its site where a graph value is demanded through it (lower/graph_flow.go).
	GraphTypes []int
	// OwnOnly changes prototype handling, never the value provenance or ownership.
	OwnOnly bool
}

func (call RecordCall) Type() Type { return call.Returns }

func (RecordCall) node() {}
