// Package ir is Adamic's intermediate representation: what the backends compile, with every type
// already proven by the checker.
//
// It holds exactly what the programs stage 0 can compile need, and grows one program at a time
// (Adamic.md). Nothing in it is speculative: an instruction exists because a fixture lowers to it
// and the oracle has checked what it prints.
package ir

// TrapRepeatPassedOver is one stop a gathered judging pass met again and passed over (Program.TrapRepeatsPassedOver):
// the pass's Go name, the stop's site, its words (its kind and reason) and how many times it was passed over.
type TrapRepeatPassedOver struct {
	Pass, Site, Words string
	Count             int
}

// TrapJudgmentAbandoned is one judging pass a first-link lowering gave up on (Program.TrapJudgmentsAbandoned):
// the pass's Go name, the site of the stop it gave up at, file:line:col or empty for an Error's, and Why, the
// kind of that stop's row: "Gap", "Echo" or "Error".
type TrapJudgmentAbandoned struct {
	Pass, Site, Why string
}

// Trap is one unit a first-link lowering couldn't lower, which it lowered as a Panic with Trap set instead:
// what stopped it, where, and in which phase. A row is a measurement, never a verdict on the program.
type Trap struct {
	// Kind is "Refused" or "NotYet", the stop's own type, "Panic" for a Go panic recovered while the unit
	// lowered, "Error" for any other error, a compiler bug among them, or "Gap" for a stretch of the
	// program lowering couldn't judge, whose Reason says which.
	Kind string
	// Reason is the stop's What, as main would have stopped with it, or the recovered panic's value.
	Reason string
	// Fix is a Refused's Fix, and empty for any other kind.
	Fix string
	// Site is where the stop is, file:line:col, in load.Program's Where form.
	Site string
	// Unit is the unit trapped: its module's path and a space, then its declaration chain joined by dots, or
	// "module" for a top-level statement that declares nothing. It's empty for a stop no unit holds, a file's
	// directive's among them, which traps nothing and is a measurement gap.
	Unit string
	// Phase is the lowering phase the unit stopped in: "Refusal" for the refusal pass, "Signature" for a
	// module function's signature, "Statics" for a class's statics, "Body" for a function's body,
	// "Statement" for a module's top-level statement, or a whole-program step's name after the bodies
	// lowered: a pass's Go name ("findCycles"), "unlowerable", "asyncPayloadFailures", "RelationOverflow"
	// or "ProgramRegion".
	Phase string
	// Suspect says a recovered Go panic or an "Error" was trapped earlier in the same lowering. Either can
	// leave lowering's state part written, so this row may be its echo rather than a wall of its own. A row
	// recorded after a whole-program pass skipped a rewrite (Program.TrapRewritesSkipped), gave up judging
	// (Program.TrapJudgmentsAbandoned) or passed over a stop it met again (Program.TrapRepeatsPassedOver) is
	// Suspect too.
	Suspect bool
	// Echo says a whole-program pass stopped inside a unit trapped already, whose leftover state may be
	// what it stopped at: no wall of its own, so the report counts it apart.
	Echo bool
}

// PlaceholderCheck records one readiness or storage-arm boundary in the checked-sites report.
type PlaceholderCheck struct{ Origin, Use, Path, Where, Status string }

// BrandMint is one mint of a brand: where, the branded target, and the phantom members it adds. A cast
// mints at its own site. An overload whose promised result adds only phantom members to its
// implementation's mints at its declaration, for every call resolving to it, and Overload names it
// ("overload 1 of sorted"); it's empty for a cast (#z1qkw7d).
type BrandMint struct {
	Where, Target string
	Members       []string
	Overload      string
}

// DispatchCheck is one admitted dispatch lookup under ruling 17: where it is, its source text, and how many keys
// its table has, each an arm whose tag check compares the kind the lookup read once with that key.
type DispatchCheck struct {
	Where, Lookup string
	Keys          int
}

// PredicateCheckCounts counts emitted overload-result directions. Unobservable
// directions are proven and are also counted separately so erasure is visible.
type PredicateCheckCounts struct {
	Proven, Checked, Unobservable int
	Sites                         []PredicateCallCheck
}

type PredicateCallCheck struct {
	Where, Function string
	Overload        int
	Directions      []PredicateDirectionCheck
}

type PredicateDirectionCheck struct {
	Direction, Status, Reason string
}

// NonNullCheckCounts records proven assertions and inserted nullish checks.
type NonNullCheckCounts struct {
	Proven, Checked int
	Sites           []NonNullCheck
}

type OverloadResultCheckCounts struct {
	Proven, Checked, Erased int
}

type NonNullCheck struct {
	Where, Expression string
	Proven            bool
}

// Export is an entry function, or a function value held in a global (Function is -1).
type Export struct {
	Name     string
	Function int
	Local    int
}

// Class is a class instantiation. Base is zero for a root; Methods has the base slots as a prefix.
type Class struct {
	ProgramRegion bool
	Graph         bool
	Source        SourceIdentity
	// Definition is the erased source identity, shared by distinct native layouts.
	Definition   int
	Name         string
	Base         int
	Constructor  int
	Fields       []Field
	OwnStart     int
	Methods      []int
	Accessors    []Accessor
	Literal      bool
	PublicFields []Field
	Static       bool
	StaticParent int   // one-based hidden parent slot, zero for a root
	StaticFlags  []int // one-based presence slot for each data slot, zero for internal storage
}

type Accessor struct {
	Name           string
	Getter, Setter int
}

const (
	Number Type = iota + 1
	Boolean
	String

	// Object is a plain object, of any shape: which fields it has is the checker's business, and the
	// runtime finds each by name.
	Object

	// Array is an array; its element type travels on the expressions and statements that read it.
	Array

	// Map is a Map; its key and value types travel on the expressions that read it. A Set is one too,
	// its values unused: the same order, keys and iteration (lower/set.go).
	Map

	// MaybeNumber is number | undefined: a number that may be missing, as Map.get gives it.
	MaybeNumber

	// Closure is a function value: code, and the variables it captured.
	Closure

	// MaybeBoolean is boolean | undefined: a boolean that may be missing, as an array of booleans'
	// element is.
	MaybeBoolean

	// Union is a value of a union whose members are held differently (string | number, number |
	// Tree): one counted reference, which says at runtime which member it is. A number is boxed to
	// be one, a boolean is one of two constant boxes, and undefined is a null reference.
	Union

	// Weak is where a Weak<Target> is kept (Adamic.md): a reference that doesn't count, held as
	// a counted handle the target is found through, which says undefined once the target is freed.
	// A value of the type exists only where it's kept (a variable, a parameter, a field, an element,
	// a map's value); reading one is WeakTarget, and keeping one is WeakOf.
	Weak

	// Semantic slot tags reserve null and undefined independently of storage.
	NullRepresentation
	UndefinedRepresentation
	// Record is a dictionary of own string entries, distinct from fixed object slots.
	Record

	// Typed arrays hold numbers in one flat buffer of the element width.
	Uint8Array
	Int32Array
	Float64Array
	Promise
	Uint16Array

	// Generator is a generator object: one counted frame (runtime/generator.h) whose cells hold the
	// body's locals between steps. Until generators are values (#qk8rztp S2), the only slot that holds
	// one is the local a for-of over a generator's call steps, and a call dropped as a statement.
	Generator

	// WeakCollection is a WeakMap or a WeakSet (runtime/weak_collection.c): a counted table keyed by
	// its keys' weak handles, so an entry holds its key without keeping it alive, and goes when the
	// key is freed. It's its own type, never a Map, so no Map operation (iteration, size, spread, a
	// graph or Program region's adoption) reaches one (ir/weak_collection.go).
	WeakCollection
)

// Maybe is the type of a value of type valueType that may be missing: number | undefined and boolean |
// undefined are each a pair of present and the value, and a reference is itself, missing as null.
func Maybe(valueType Type) Type {
	switch valueType {
	case Number:
		return MaybeNumber
	case Boolean:
		return MaybeBoolean
	}
	return valueType
}

// Local is a variable: its name as written, for reading the output, and its type.
type Local struct {
	ProgramRegion bool
	GraphCell     bool
	// Uninitialized uses the temporal-dead-zone readiness state until the first assignment.
	Uninitialized         bool
	Placeholder           string
	InitializerExpression string
	// UnsetField identifies a tagged, flow-bounded factory save.
	UnsetField string
	Hoisted    bool
	Name       string
	Type       Type
	Source     SourceIdentity

	// Global is a variable declared at the module's top level, which functions can read and write.
	Global bool

	// NamespaceState stays unready until assigned when its type excludes undefined.
	NamespaceState bool

	// NamespaceVarDeclared is a namespace member declared with var: it has hoisted storage, and its initializer is an
	// assignment in source order.
	NamespaceVarDeclared bool

	// Function is the function that declares it, -1 for the module's top level.
	Function int

	// Captured is a variable some closure reads or writes: it lives in a cell, shared by reference.
	Captured bool
	// Preallocated cells exist before their source initializer executes.
	Preallocated bool
	// EnvironmentCell is an interior slot of its function's FrameEnvironment.
	EnvironmentCell bool
	// IterationCell is a separately counted binding held by an async frame slot.
	IterationCell bool
	// NestedFunction is the named declaration this binding holds, plus one.
	NestedFunction int

	// Ready is the readiness local index plus one for a switch lexical binding.
	// Its storage exists at switch entry, but its declaration initializes it later.
	Ready int

	// ExpressionAssigned excludes conditional expression writes from statement liveness and moves.
	ExpressionAssigned bool

	// Borrowed is a reference parameter the function only looks at: its caller keeps the value alive
	// for the whole call, so the function neither retains it on entry nor releases it on the way out
	// (Adamic.md#borrowed-parameters). Nothing ever assigns a borrowed parameter.
	Borrowed bool

	// ConstantClosure is the function index plus one for a const initialized directly
	// with a closure literal. Zero means no such proof.
	ConstantClosure int

	// Counter is a for loop's counter proven to hold only whole numbers no larger than 2^53, each a
	// double exactly, so the native backend keeps it in an integer and reads it as the same double
	// (go/compiler/lower/counters.go). Only the loop's update ever writes it, by a whole invariant step.
	Counter bool

	// CounterGuard is a native-only integer specialization at this local's for
	// block. The original double block is retained as its fallback.
	CounterGuard *CounterGuard
}

// Node is one piece of a program's tree: an Expression or a Statement, and nothing else. Its method is
// unexported, so only this package's types are Nodes (node.go lists them all), and a walk over the tree that
// asks what a piece is, by reflection or by a type switch, is handed one of them rather than any value.
type Node interface {
	node()
}

// Expression is a value. Evaluating a String expression yields a reference its consumer owns: the
// backend releases it once used, or hands it to a variable that does.
type Expression interface {
	Node
	Type() Type
}

// Field is one field of an object literal.
type Field struct {
	// Nullish is the semantic tag for a null pointer written from Value, or zero
	// when its static type admits neither null nor undefined in bare pointer storage.
	Nullish Type
	// Absent reserves a typed slot without an observable own property.
	Absent bool
	// Uninitialized reserves storage without making its typed value readable.
	Uninitialized bool
	// Unset has an observable nullish payload, without typed-use readiness.
	Unset   bool
	Name    string
	Value   Expression
	Private bool
}

// Method is one of a class's methods: its name, and the function that is it, whose first parameter
// is this.
type Method struct {
	Name     string
	Function int
}

// Operator is an arithmetic, comparison, equality or logical operator.
type Operator int

const (
	Add Operator = iota + 1
	Subtract
	Multiply
	Divide
	Remainder
	Power
	Less
	LessOrEqual
	Greater
	GreaterOrEqual
	Equal
	NotEqual
	And
	Or
	Not
	Negate
	Plus

	// The bitwise operators, on numbers, each through ToInt32 or ToUint32 as JavaScript's are: &, |,
	// ^, <<, >>, >>> and ~.
	BitAnd
	BitOr
	BitXor
	ShiftLeft
	ShiftRight
	ShiftRightUnsigned
	BitNot
)

// Statement is one step of a program.
type Statement interface {
	Node
	statementMarker
}

// statementMarker is what makes a Node a Statement rather than an Expression: each statement's statement(), an empty
// method nothing calls, which says only which kind of piece the type is.
type statementMarker interface {
	statement()
}

// Stream is where a line is written.
type Stream int

const (
	Stdout Stream = 1
	Stderr Stream = 2
)

type (
	// SourceLine names the next source statement in an entry-relative file.
	SourceLine struct {
		File string
		Line int
	}

	// WriteLine writes a string and a newline: console.log and console.error with one string.
	WriteLine struct {
		Stream Stream
		Value  Expression
	}

	// AllocateEnvironment is one frame allocation site, visible to future placement analysis.
	AllocateEnvironment struct{ Cells []int }

	// Declare introduces a local with its first value.
	Declare struct {
		// Uninitialized allocates only a captured cell, with its ready bit clear.
		Uninitialized bool
		// CopyCell starts the next for-header binding with the current value.
		CopyCell bool
		Local    int
		Value    Expression
	}

	// Assign gives a local a new value, releasing the old one if it's a string. Checked is as for
	// Read: a write to an unready switch binding or a global from inside a function.
	Assign struct {
		Local         int
		Value         Expression
		Checked       bool
		Uninitialized bool // A literal placeholder resets the existing readiness flag.
	}

	// Evaluate evaluates an expression for its effects and discards the value: a call as a statement.
	Evaluate struct{ Value Expression }

	// Panic is the prelude's panic(message): write "adamic: panic: <message>" and exit 70. With Trap set it's
	// a first-link trap instead, a unit a first-link lowering couldn't lower (Program.Traps), which writes
	// "adamic: first-link trap: <message>" and exits 75, so a run that reaches one is never a pass.
	Panic struct {
		Message Expression
		Trap    bool
	}

	// SetIndex is array[index] = value, at an index the array has: anywhere else it panics, in both
	// backends, where JavaScript would grow the array or leave a hole.
	SetIndex struct {
		Array, Index, Value Expression
		Element             Type
		// Site is which write of the program this is, for the cycle finder (lowering keeps the type of
		// what it writes into), or 0 when nothing recorded one.
		Site int
	}

	// SetProperty is object.name = value: the field takes the value, and lets go of what it held.
	SetProperty struct {
		// Nullish has the same value contract as Field.Nullish.
		Nullish       Type
		DeclaredType  string // printed declared field type for checked-write diagnostics
		Record        bool   // write into counted own-key storage
		Uninitialized bool
		// Unset stores observable null or undefined while typed-use readiness is false.
		Unset  bool
		Object Expression
		Name   string
		Value  Expression
		// Class is as Property's.
		Class int
		// Site is which write of the program this is, for the cycle finder (lowering keeps the type of
		// what it writes into), or 0 when nothing recorded one.
		Site   int
		Define bool // class field initialization defines an own data property
		// ViewReceiverTypeId is the checker type of the write's static receiver, as Property's is of a read's, so a
		// write through a checked view is checked and boxed under the same CheckedFieldKey its read is.
		ViewReceiverTypeId int
	}

	// Return leaves the function, with Value unless it returns void.
	Return struct{ Value Expression }

	// If runs Then when Condition holds, and Else (perhaps empty) when it doesn't.
	If struct {
		Condition  Expression
		Then, Else []Statement
	}

	// Loop is every loop: for, while and do...while. Body runs while Condition holds (checked before
	// the body, or after it when CheckAfter is set), and Update runs after each pass, continue
	// included.
	Loop struct {
		Labels     []string
		Condition  Expression
		Test       []Statement // normalization before every loop condition
		Body       []Statement
		Update     []Statement
		CheckAfter bool

		// PerIteration are the for (let ...) variables, each its own copy in every iteration, as
		// JavaScript makes them: a closure made in one iteration keeps that iteration's value.
		PerIteration []int
	}

	// Block is a scope: locals declared in it are released when it ends. Closes, when set, is one
	// more than the local of an iterable view's dispatch (lower/iterable_views.go): every way out of
	// the block, its end, a break, a return, a throw or a jump to an outer label, closes the iterator
	// that local holds before letting go of it, as a for-of's exit calls return() (#qk8rztp S2c-1).
	Block struct {
		Body   []Statement
		Closes int
	}

	// ForOf runs Body once per element of Iterable, with the element in Local. Over an array, its
	// length is read again before each pass, as JavaScript's array iterator does; over a string, the
	// elements are its code points, each a string.
	ForOf struct {
		ElementCheck *ViewElementCheck
		Labels       []string
		Iterable     Expression
		Element      Type
		Local        int
		Body         []Statement

		// Pattern, when set, destructures each element, a tuple, into locals: for (const [a, b] of
		// pairs). Local is unused then.
		Pattern []Binding

		// RegexIterator consumes lazy RegExp matchAll results.
		RegexIterator bool

		// Over a Map, MapPart is what each step gives: "entries" ([key, value], destructured by
		// Pattern), "keys" or "values" (in Local), with Key and Value the map's types.
		MapPart    string
		Key, Value Type
	}

	// Switch matches Value against each case's tests in order with ===, and runs the first match's
	// Body, or Default's when none matches. A break inside a case leaves the switch. Source
	// fallthrough is expressed by lowering as entry dispatch followed by sequential guarded bodies.
	Switch struct {
		Value   Expression
		Cases   []Case
		Default []Statement
	}

	// Depth counts the enclosing loops and switches skipped by a labeled break.
	// Zero is the innermost breakable, as for an unlabeled break.
	Break struct {
		Depth int
		Label string
	}
	Continue struct{ Label string }

	// Throw throws Value, an Error: to the innermost Try around it, or out of the function, whose
	// caller passes it on the same way, or, out of every function, as a panic of String(Value).
	Throw struct {
		Value Expression
		// DirectError is lowering evidence that the source throw directly constructs a built-in Error.
		// The getter walk reads this evidence after lowering.
		DirectError bool
	}

	// Try runs Body; if a throw leaves it, Catch runs with the error in CatchLocal (-1 when the catch
	// binds nothing). Finally runs after either, however they're left, and a throw neither caught nor
	// thrown by Finally goes on after it. HasCatch and HasFinally say which clauses there are.
	Try struct {
		Body, Catch, Finally []Statement
		CatchLocal           int
		HasCatch, HasFinally bool
	}
)

// Binding is one name in a destructuring pattern: the local it declares, and the field it reads.
type Binding struct {
	Local int
	Field string
	// Where is the name's site, file:line:column, set only where it's read as a union, for native's stop
	// (field_stops.go).
	Where string
}

// Case is one switch case: the constants it matches, and what it runs.
type Case struct {
	Tests []Expression
	Body  []Statement
}

func (SourceLine) statement()          {}
func (WriteLine) statement()           {}
func (AllocateEnvironment) statement() {}
func (Declare) statement()             {}
func (Assign) statement()              {}
func (Evaluate) statement()            {}
func (Panic) statement()               {}
func (SetProperty) statement()         {}
func (SetIndex) statement()            {}
func (Return) statement()              {}
func (If) statement()                  {}
func (Loop) statement()                {}
func (Block) statement()               {}
func (ForOf) statement()               {}
func (Switch) statement()              {}
func (Break) statement()               {}
func (Continue) statement()            {}
func (Throw) statement()               {}
func (Try) statement()                 {}

// SourceIdentity is independent of the order declarations are lowered.
// Module is relative to the entry file's directory (the program root).
// Declaration holds class/function ancestry. Anonymous functions are indexed within
// their enclosing declaration; repeated same-spelling declarations have a local collision suffix.
// Specialization distinguishes concrete instantiations of the same declaration.
type SourceIdentity struct {
	Module         string
	Declaration    []string
	Specialization string
	// Role distinguishes generated adapters from same-spelling source declarations.
	Role string
}

// MainModule records a module's contiguous statements, in ECMAScript execution order.
// Any prefix of Main not covered by these counts is compiler-generated initialization.
type MainModule struct {
	Module     string
	Statements int
}
