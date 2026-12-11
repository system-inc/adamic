package ir

// ArraySearch is array.indexOf(Value), with ===, and array.includes(Value), with SameValueZero,
// which finds NaN.
type ArraySearch struct {
	Array, Value Expression
	From         Expression
	Element      Type
	Includes     bool
	Last         bool
}

func (search ArraySearch) Type() Type {
	if search.Includes {
		return Boolean
	}
	return Number
}

func (ArraySearch) node() {}
