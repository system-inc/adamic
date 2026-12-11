package ir

// CallClosure calls a function value. Returns is its result type, 0 for void.
type CallClosure struct {
	// Direct identifies canonical sibling code sharing Closure as its environment.
	Direct       int
	Bound        bool   // call the target and receiver kept by the current bound closure
	BoundName    string // class method name, for result ownership on the kept code arm
	Closure      Expression
	Arguments    []Expression
	Spread       []bool
	FunctionType int
	Returns      Type

	// ArgumentTypeIds is lowering's number for each argument's checker types, in order, or 0 where
	// it named none, a spread's among them: what the cycle finder judges an argument to a function
	// value whose targets are Unknown by (lower's graphFlows, #x490w4a). Shorter than Arguments
	// where a call was made without it.
	ArgumentTypeIds []int

	// Packs is what each argument of a call with a Spread packs, in order: a fixed one as it's held, a
	// spread's elements as they're held, and 0 for an empty array literal's spread, which packs
	// nothing (lower's spreadPacks, set once the arguments are final). The emitter copies each rest
	// tail from the pack by it, so a tail makes each slot what it holds (copySegments). nil without a
	// Spread.
	Packs []Type

	// Optional is ?. on the call itself. Through an interface, object.name?.(...) (Closure is an
	// ir.Property whose Method is set), the object's function value or method is looked up once,
	// before the arguments, and called if it's there; where the object has none by that name, or its
	// field holds undefined, the call is undefined (Returns holds it) and the arguments aren't
	// evaluated. On a plain callee, callback?.(...), Closure is a function value whose type holds
	// undefined and no null: it's evaluated once and tested before the arguments, and where it's
	// undefined the call is undefined, with no argument evaluated. Lowering makes it on no other
	// callee, through no checked view, and never on a Bound or Direct call.
	Optional bool
}

func (closure CallClosure) Type() Type { return closure.Returns }

func (CallClosure) node() {}
