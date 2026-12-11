package ir

// ArraySort is array.sort(comparator): one of the module's functions (Comparator), or a function
// value (Callback, when it isn't nil). It sorts in place, stably, and is the array.
type ArraySort struct {
	CallbackType int
	Array        Expression
	Comparator   int
	Callback     Expression
	Element      Type
}

func (ArraySort) Type() Type { return Array }

func (ArraySort) node() {}
