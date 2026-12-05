package ir

// Function is a function declaration.
type Function struct {
	// SourceLength is ECMAScript length: parameters before the first default or rest.
	SourceLength  int
	ProgramRegion bool
	GraphClosure  bool
	// CheckedUnionNarrow marks a synthetic checked load so non-null assertions can use its stored input.
	CheckedUnionNarrow bool
	Name               string
	MethodName         string
	Position           SourcePosition
	Boundary           FunctionBoundary
	Source             SourceIdentity

	// Parameters are locals, in order.
	Parameters []int

	// ArgumentsCount is the one-based local for the hidden actual argument count.
	ArgumentsCount int
	ReadsArguments bool
	// ForwardsArguments is the one-based target of an implementation-only adapter.
	ForwardsArguments int
	// Receiver excludes the leading implementation-only this from that count.
	Receiver bool
	// OptionalParameters records source presence independently of reference representation.
	OptionalParameters SortedMap[int, bool]
	// RestElement identifies the final parameter as a rest array.
	RestElement Type

	// Returns is the result's type, or 0 for void.
	Returns      Type
	Async        bool
	AsyncSite    int  // diagnostic source site of the async or generator declaration
	AsyncReturns Type // body payload; Returns is Promise for an async function

	// Generator is a function* declaration: a call makes its frame and runs none of the body, and
	// each GeneratorNext runs the body to its next yield (ir/generator.go). Returns is Generator, and
	// Yields is what each yield hands the consumer, one slot wide.
	Generator bool
	Yields    Type
	// ResumeMayThrow is a generator whose body a throw can leave: a GeneratorNext of it is then a
	// call that can throw, and its consumer tests for one before it reads done. Lowering works it out
	// beside MayThrow, which stays false for a generator, since its call runs none of the body.
	ResumeMayThrow bool

	Body []Statement

	// Closure is a function value made where it's written (an arrow function), and Environment the
	// captured variables it reaches through its cells, in order.
	Closure     bool
	Environment []int
	// NestedParent is the enclosing function plus one for a named nested declaration.
	NestedParent int
	// ForwardedNestedParent identifies a named group called directly from this
	// anonymous closure. Its complete shared layout is forwarded after lowering.
	ForwardedNestedParent int
	// FrameEnvironment is the layout of the single entry allocation for this frame.
	// An IterationCell slot holds the current separately counted binding.
	FrameEnvironment []int
	NestedFrame      bool
	// FrameIdentity is a synthetic cell plus one, anchoring canonical nested values.
	FrameIdentity int
	// ReferenceParents are lexical groups whose completed layouts this closure needs.
	ReferenceParents []int

	// MayThrow is a function a throw can leave (documentation/memory.md, "Exceptions"): its callers test for
	// one after each call. Lowering works it out over the call graph once every function is lowered.
	MayThrow bool

	// Foreign, when set, is the native call this function's body stands for (foreign.go).
	Foreign *Foreign
}

func (function Function) BodyReturns() Type {
	if function.Async {
		return function.AsyncReturns
	}
	if function.Generator {
		// A generator's body returns no value its consumer reads: return v is not yet built.
		return 0
	}
	return function.Returns
}

// Suspends is a function whose body runs on a counted frame and can stop part way and go on later:
// an async function at an await, a generator at a yield. Each reader of Async decides whether it
// means this or async alone.
func (function Function) Suspends() bool { return function.Async || function.Generator }
