package ir

// ArrayJoin is Array.join(Separator), writing each element as String() would.
type ArrayJoin struct {
	Array     Expression
	Separator Expression
	Element   Type
	Depth     int
}

func (ArrayJoin) Type() Type { return String }

func (ArrayJoin) node() {}
