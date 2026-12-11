package ir

// ArrayVisit is one of the array methods that call a function per element, in order, with the
// element, its index and the array. The length is read once before the first call.
// Searches Get removed indices as undefined; the other visits skip them.
// Returns is what the callback returns, 0 for nothing; every
// method but forEach requires a boolean.
type ArrayVisit struct {
	ElementCheck  *ViewElementCheck
	GraphTypes    []int
	ProgramRegion bool
	// SearchFirst and SearchUndefined preserve the callback's declared value contract.
	// SearchElementName names the checker type in a failed search call.
	// SearchNull preserves a present null when boxing nullable-reference storage.
	SearchNull        bool
	SearchFirst       Type
	SearchUndefined   bool
	SearchElementName string
	CallbackType      int
	Method            string
	Array             Expression
	Callback          Expression
	Element           Type
	Returns           Type
}

func (visit ArrayVisit) Type() Type {
	switch visit.Method {
	case "filter":
		return Array
	case "some", "every":
		return Boolean
	case "findIndex", "findLastIndex":
		return Number
	case "find", "findLast":
		return Maybe(visit.Element)
	}
	return 0
}

func (ArrayVisit) node() {}
