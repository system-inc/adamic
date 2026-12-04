package ir

// ArrayReduce is array.reduce(Callback, Initial): the callback called per element with what it
// last returned (Initial the first time), the element, its index and the array, read and skipped
// as ArrayVisit does. Result is Initial's type, and the callback's.
type ArrayReduce struct {
	ElementCheck             *ViewElementCheck
	CallbackType             int
	Array, Callback, Initial Expression
	Element, Result          Type

	// InitialTypeID and ArrayTypeID are lowering's numbers for Initial's checker types and Array's, or
	// 0 where it named none: what the cycle finder judges a callback whose targets are Unknown is
	// handed by (lower's graphFlows, #x490w4a).
	InitialTypeID, ArrayTypeID int
}

func (reduce ArrayReduce) Type() Type { return reduce.Result }

func (ArrayReduce) node() {}
