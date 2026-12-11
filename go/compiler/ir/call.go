package ir

// Call calls a function. Returns is its result type, 0 for void.
type Call struct {
	Function  int
	Arguments []Expression
	// Spread marks array arguments expanded at the call, in evaluation order.
	Spread []bool
	// ArgumentCount forwards a caller count through a compiler-generated adapter.
	ArgumentCount Expression
	RestPacked    bool
	ForwardCount  bool
	Returns       Type

	// Virtual is a one-based method slot. Function supplies its static signature.
	Virtual  int
	Accessor string
	Setter   bool
}

func (call Call) Type() Type { return call.Returns }

func (Call) node() {}
