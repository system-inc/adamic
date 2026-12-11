package ir

// ArrayReverse is array.reverse(): in place, and the array.
type ArrayReverse struct{ Array Expression }

func (ArrayReverse) Type() Type { return Array }

func (ArrayReverse) node() {}
