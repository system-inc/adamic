package ir

// ArrayIndex is array[index]: the element, or undefined when index isn't one of the array's (a
// null reference, or a Maybe pair). Relative is array.at(index), where a negative index counts
// from the end and a fraction truncates.
type ArrayIndex struct {
	Array, Index Expression
	Element      Type
	Relative     bool
	Optional     bool // array?.[index], skipping the index when the receiver is missing
}

func (index ArrayIndex) Type() Type { return Maybe(index.Element) }

func (ArrayIndex) node() {}
