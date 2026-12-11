package ir

// ArrayMap is array.map(callback): a new array of the callback's results, each called with the
// element, its index and the array.
type ArrayMap struct {
	ElementCheck  *ViewElementCheck
	GraphTypes    []int
	ProgramRegion bool
	CallbackType  int
	Array         Expression
	Callback      Expression
	Element       Type
	Result        Type
}

func (ArrayMap) Type() Type { return Array }

func (ArrayMap) node() {}
