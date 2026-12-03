// Package ir is Adamic's intermediate representation: what the backends compile, with every type
// already proven by the checker.
//
// It holds exactly what the programs stage 0 can compile need, and grows one program at a time
// (docs/0.1.md). Nothing in it is speculative: an instruction exists because a fixture lowers to it
// and the oracle has checked what it prints.
package ir

import "fmt"

// Program is one compiled Adamic program.
type Program struct {
	// RegExpServedView confines prototype presence emission to programs serving RegExp test.
	RegExpServedView     bool
	ProgramRegion        bool
	ProgramTypes         SortedMap[int, bool]
	GraphTypes           SortedMap[int, bool]
	ViewOrigins          []Expression
	ViewArrayUses        []ViewArrayUse
	ViewLegacyNullArrays bool // Legacy nullable-pointer slots have no distinct null tag.
	ViewArrayCasts       []ViewArrayCast
	ViewContracts        []ViewContract
	ViewContractTypes    SortedMap[int, ViewContractID]
	// PlaceholderSources records source-slot provenance during lowering, keyed by declaration.
	PlaceholderSources SortedMap[string, string]
	PlaceholderViews   SortedMap[string, string]
	PlaceholderChecks  []PlaceholderCheck
	// BrandMints lists every erased cast, and every overload's promised result, that adds only phantom brand
	// members, for the checked report (rulings.md:29, #yth65gz, #z1qkw7d).
	BrandMints []BrandMint
	// DispatchChecks lists every dispatch lookup ruling 17 admits, each checking x's tag against the key its call
	// takes, for the checked report (lower's dispatch_lower.go, #d1chbm7).
	DispatchChecks []DispatchCheck

	// argumentFacts caches PackedCountNeeded's whole-program derivation (argument_slots.go).
	argumentFacts *argumentFacts
	// methodTables caches MethodsNamed's walk of every method table (call_targets.go).
	methodTables *methodTables
	// UninitializedFields records the field names whose readiness can be observed.
	UninitializedFields SortedMap[string, bool]
	FactoryFields       SortedMap[string, string]
	// PredicateChecks counts overload-result directions, per emitted call site.
	// Unobservable is included in Proven: no narrowed read consumes that region.
	PredicateChecks PredicateCheckCounts

	// CheckedFields are the fields checked at every object read and write: a view member under its CheckedFieldKey, a
	// record's field or a merged class's under its bare name. CheckedField reads it.
	CheckedFields SortedMap[string, bool]
	NonNullChecks NonNullCheckCounts
	Generated     []*GeneratedType
	AsyncEntry    int // one-based ordinary function for module suspension, zero when synchronous

	// OverloadResultChecks counts the calls to an overload whose result narrows its implementation's
	// (rulings.md:127): proven by the body, checked at the call, or erased where no read reaches the result.
	OverloadResultChecks OverloadResultCheckCounts

	// PlainReceivers are the receiver types, by the id CheckedFieldKey takes, lowering proved never hold a record or an
	// instance of a class merged with an interface, which a bare-name CheckedFields entry stands for, so CheckedField
	// doesn't check a read or write through them by a bare name (lower's plainReceiver, #9jnjwrw).
	PlainReceivers SortedMap[int, bool]

	// WidenedReads are the field reads through a type that doesn't check the field, made where the receiver may hold a
	// value a checked view admitted (lower's checkViewWidenedReads, #zpzm9ta), each checked by name against its own
	// declared type as a view member's read is. They're keyed per site by WidenedReadKey, so a read nothing demands
	// stays plain. CheckedRead reads it.
	WidenedReads SortedMap[string, bool]

	// Source is the entry file's base name, as written, for the header of what the backends emit.
	Source string

	// MainModules preserves module boundaries after lowering concatenates Main.
	MainModules []MainModule

	// Strings are the program's string constants, as UTF-8, in first-use order.
	Strings []string

	// BoundaryStrings belong only to declaration metadata, never codegen.
	BoundaryStrings BoundaryStringTable

	// Regexps contain immutable C bytecode compiled during lowering.
	Regexps []RegExpProgram

	// Locals are every variable the program declares, each its own, so shadowing is already resolved.
	Locals []Local

	// Functions are the module's function declarations, callable from anywhere in it.
	Functions []Function

	// Exports names the entry module's exported functions by their source names.
	Exports []Export

	// Classes carry nominal identity, prefix field layouts and method slots. IDs are one-based.
	Classes       []Class
	MethodTargets SortedMap[int, []int]

	// StructuralMethodThunks records methods reachable through a source interface receiver.
	// Nil keeps conservative admission for hand-built IR. Count candidates remain independent.
	StructuralMethodThunks SortedMap[int, bool]

	// FunctionTypeTargets is the closed-world set for each checker function type.
	FunctionTypeTargets SortedMap[int, []int]
	// Packed calls reserve fixed words and separate rest tails, never a count word.
	FixedArgumentSlots int
	RestArgumentSlots  SortedMap[RestArguments, int]
	// RestGraphTypes is each rest layout's pack identities, read as an array literal's GraphTypes.
	// The caller packs the tail outside lowering, so a pack whose array is on a cycle is made in
	// the graph region by these, or it holds the region from outside and both leak (#2zhhwaz).
	RestGraphTypes SortedMap[RestArguments, []int]

	// Main is what the program does, in order.
	Main []Statement

	// ClosuresMayThrow says a function value somewhere in the program can throw, or a class's method,
	// which a call through an interface reaches where it would a function value. Which one a call
	// through a function value reaches isn't known, so every such call can then throw: one written
	// out, and the ones the runtime's loops make (map, the visits, reduce, Array.from, sort), whose
	// callers test for it after each.
	ClosuresMayThrow bool

	// HiddenRecordKeys is every key some module defines on a record non-enumerable and read-only
	// (Object.defineProperty, RecordCall's "defineHidden"), each a string literal there. A record write
	// or delete that meets such a key throws, as on Node, so one whose key may be one of these tests
	// for it (RecordWriteMayThrow); in a program without any, none does.
	HiddenRecordKeys SortedMap[string, bool]

	// ObjectsMayFreeze says the program calls Object.freeze somewhere. A write to a frozen object
	// throws Node's TypeError, and which objects a freeze reaches isn't known across aliases and calls,
	// so in such a program every object write can throw (FrozenWriteMayThrow); in one without, none does.
	ObjectsMayFreeze bool

	// Traps are the units a first-link lowering (lower's Options.FirstLinkTraps) lowered as traps, in the
	// order it met them. A program lowered any other way has none.
	Traps []Trap
	// TrapRewritesSkipped names each whole-program pass that rewrites the IR whose work past a stop a
	// first-link lowering skipped, in the order skipped. What runs after such a skip may be lowering's own
	// echo rather than a wall, so every Trap recorded after the first is Suspect.
	TrapRewritesSkipped []string
	// TrapJudgmentsAbandoned is each whole-program pass that only judges the IR which a first-link lowering
	// stopped judging partway, in the order abandoned: its rerun met a stop it couldn't place or one it met
	// before (a Gap), one inside a unit trapped already (an Echo), or an error that names no site (an Error),
	// and every unit past it went unjudged. A program with any is no program to emit, since its units can't
	// be told judged from not, and every Trap recorded after the first is Suspect.
	TrapJudgmentsAbandoned []TrapJudgmentAbandoned
	// TrapRepeatsPassedOver is each stop a gathered judging pass met again in a later run, at a site with words it
	// recorded in an earlier one, which the first link passed over rather than abandoning the judgment: a finding
	// the program's shared types make, which its unit's trap can't take away (#wavembw wall 12 A). Count is how
	// many times it was passed over. Every Trap recorded after the first is Suspect.
	TrapRepeatsPassedOver []TrapRepeatPassedOver
}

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

type PlaceholderUse struct {
	Value                    Expression
	Origin, Use, Path, Where string
	CheckArm                 bool
	Of                       Type
}

func (use PlaceholderUse) Type() Type { return use.Of }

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

	// MayThrow is a function a throw can leave (docs/memory.md, "Exceptions"): its callers test for
	// one after each call. Lowering works it out over the call graph once every function is lowered.
	MayThrow bool

	// Foreign, when set, is the native call this function's body stands for (foreign.go).
	Foreign *Foreign
}

// Type is a value's representation. The checker proved the TypeScript type; this is what's left of
// it at runtime.
type Type int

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

	// Weak is where a Weak<Target> is kept (docs/memory.md): a reference that doesn't count, held as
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

// IsMaybe reports whether a value of the type is one of Maybe's pairs.
func (irType Type) IsMaybe() bool {
	return irType == MaybeNumber || irType == MaybeBoolean
}

// Present is the type a Maybe pair holds when it's present, and any other type itself.
func (irType Type) Present() Type {
	switch irType {
	case MaybeNumber:
		return Number
	case MaybeBoolean:
		return Boolean
	}
	return irType
}

// IsReference reports whether a value of the type lives on the heap and is counted.
func (irType Type) IsReference() bool {
	return irType == String ||
		irType == Object ||
		irType == Array ||
		irType == Map ||
		irType == Record ||
		irType == Closure ||
		irType == Union ||
		irType == Weak ||
		irType == Promise ||
		irType == Generator ||
		irType == WeakCollection ||
		irType.IsTypedArray()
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

	// NamespaceVar has hoisted storage; its initializer is an assignment in source order.
	NamespaceVar bool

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
	// (docs/memory.md, "Borrowed parameters"). Nothing ever assigns a borrowed parameter.
	Borrowed bool

	// ConstantClosure is the function index plus one for a const initialized directly
	// with a closure literal. Zero means no such proof.
	ConstantClosure int

	// Counter is a for loop's counter proven to hold only whole numbers no larger than 2^53, each a
	// double exactly, so the native backend keeps it in an integer and reads it as the same double
	// (internal/lower/counters.go). Only the loop's update ever writes it, by a whole invariant step.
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

type (
	NumberConstant  struct{ Value float64 }
	BooleanConstant struct{ Value bool }
	StringConstant  struct{ Index int }

	// Read reads a local. Of is the local's type, so a Read is typed without the program in hand.
	// Checked guards switch lexical bindings, captured cells, and globals whose initialization
	// is not proven, including function bodies and cyclic module evaluation. JavaScript throws
	// in the temporal dead zone; Adamic checks it out loud.
	Read struct {
		Local     int
		Of        Type
		Checked   bool
		Readiness string
		Unset     bool // Reads honest placeholder storage, preserving undefined.
	}

	// Call calls a function. Returns is its result type, 0 for void.
	Call struct {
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

	HasAccessor struct {
		Object Expression
		Name   string
	}

	// InstanceOf tests nominal identity along a class ancestry chain.
	InstanceOf struct {
		Value Expression
		Class int
		Exact bool
	}

	// Unary is -, +, ! and ~ on its operand.
	Unary struct {
		Operator Operator
		Operand  Expression
	}

	// Binary is an operator whose operands are already of the types it takes (the checker and
	// lowering saw to that): arithmetic on numbers, comparison of numbers, equality of like types,
	// bitwise operations on numbers, and && and || on booleans or maybe booleans, which short-circuit.
	Binary struct {
		Operator    Operator
		Left, Right Expression
	}

	// NumberToString is String(value), as a template literal and string + number write it.
	NumberToString struct{ Value Expression }

	// BooleanToString is String(value): "true" or "false".
	BooleanToString struct{ Value Expression }

	// Concat joins strings, as + and template literals do. Site is the template or + it was written
	// as, a diagnostic site (lowering's stringSites, from 1), or 0 for one lowering made itself.
	Concat struct {
		Parts []Expression
		Site  int
	}

	// Conditional is the ?: operator.
	Conditional struct {
		Condition         Expression
		WhenTrue, WhenNot Expression

		// Of, when set, is what the conditional gives where its branches' own types don't say:
		// flag ? text : undefined is a string that may be missing, though one branch is undefined.
		Of Type
	}

	// ObjectLiteral makes an object. With Spread, it's { ...Spread, fields }: a copy of Spread's
	// object, whatever its shape, with Fields replaced (each one a field Spread's type has), or, with
	// SpreadWith, a fresh object built from Spread's own keys and Fields.
	//
	// SpreadMaybeUndefined says Spread may be undefined, and then JavaScript's { ...undefined } is
	// {}: the object made is Empty, each of the source type's fields the literal doesn't give, as
	// undefined (what JavaScript reads from a field that isn't there), with Fields written into it.
	ObjectLiteral struct {
		ProgramRegion bool
		// Record uses counted own-key storage when indexed aliases can add fields.
		Record          bool
		GraphTypes      []int
		SpreadReadiness string
		// Class is the nominal class ID, or zero for a plain object.
		Class                int
		Spread               Expression
		Fields               []Field
		NoReuse              bool
		SpreadMaybeUndefined bool
		Empty                []Field

		// SpreadWith says a field can't land in the slot Spread brings for it: one of another kind than the
		// source's slot, one the source's type makes optional, or one it doesn't declare, which by width the
		// actual source may hold anyway (lower's spreadOverwrite, #k7g6f9h). Natively the object is then
		// adamic_object_spread_with's, whose shape is made at run time from the actual source's own keys,
		// each at its index, then each of Fields the source lacks, appended in the literal's order, every
		// slot the kind of the value that fills it, in Node's key order. Its layout is no static one, so
		// every field it holds is read by name. It is never the source taken over (NoReuse).
		SpreadWith bool

		// SpreadGetters are the getters a spread may run: natively the copy calls the getter of every
		// accessor its source's class chain owns (runtime/object.c's adamic_object_copy_checked), an
		// object literal's own accessors among them, which lowering registers as a class. It is a set
		// read off the accessor registry, never a test of the source's type, since a getter satisfies
		// a declared plain field (Memory's and Compiler's ruling on #qk8rztp S2c-2b): every getter on
		// the chain of every registered class whose instances are assignable to the type the spread
		// sees, and all of them where that type isn't known. Empty when no getter is registered.
		// SpreadSite is lowering's number for the type the spread sees, one-based, zero when unknown.
		SpreadGetters []int
		SpreadSite    int

		// Tuple is a tuple written out, [key, value]: natively an object whose fields are named "0",
		// "1" and on, as every tuple is, and in JavaScript an array, as the source's is. (What 0.2
		// lowers reads a tuple only by its fields, which an object answers the same way, new Map's
		// pairs included: ECMA-262 reads each by "0" and "1".)
		Tuple bool

		// Methods are, for the object a class's constructor makes, the class's methods, which a call
		// through an interface the class implements finds by name (Property.Method).
		Methods []Method
	}

	// Property reads a field. Of is its type. Optional is ?., which is undefined when Object is: a
	// number field read that way is number | undefined.
	Property struct {
		ViewContract       ViewContractID
		ViewTypeID         int
		ViewReceiverTypeID int
		ViewWhere          string
		ViewOrdinary       bool

		// View names a required field read whose presence, readiness and representation are checked.
		View        string
		ViewType    string
		ViewAllowed []Expression
		// Readiness is the source expression for a checked field read, empty when proven ready.
		Readiness string
		Unset     bool
		UnsetType Type
		Object    Expression
		Name      string
		Of        Type
		Optional  bool
		// Absent is an optional own field: a shape without it reads as undefined.
		Absent bool
		// Class is, when the field is one of a class's, that class's constructor plus one, and 0
		// otherwise: the constructor's object has the class's layout, so the field's place in it is
		// known, for an object that has that layout.
		Class int
		// Method says the read is a call's callee, object.name(...), through a type that isn't a
		// class: an interface or an object type. The object may be a class's, whose methods aren't
		// fields, so the call takes the object's own function value if it has one and otherwise its
		// class's method, called with the object as this. A method can't be read any other way
		// (docs/0.1.md), so only a callee is one: the CallClosure's Closure, or the field a narrowing's
		// Defined holds there (MethodCallee).
		Method bool
		// MethodTruthiness observes a structural method slot as a boolean without detaching it, and a
		// required field read through a checked view only to test it (lower's viewFieldPresence): the
		// value's own slot, its class's method or a record's own key, absence answering false.
		MethodTruthiness bool
		// SlotDefined observes, as MethodTruthiness does, whether the slot holds anything but undefined,
		// absence answering false: a presence test's (value as T).f !== undefined (viewFieldPresence).
		SlotDefined bool
		// NotRecord says a storage test excluded records, so a bare-name
		// checked-field entry does not apply.
		NotRecord bool
		// ResolvedWeakHeap marks a new class or Error branch's own slot read.
		// Its descriptor is already resolved by the weak helper.
		ResolvedWeakHeap bool
	}

	// ArrayLiteral makes an array. Where Spread is set, the element at that position is an array of the
	// same elements, spread into this one at that point in the evaluation, as JavaScript does.
	ArrayLiteral struct {
		ProgramRegion bool
		GraphTypes    []int

		Element  Type
		Elements []Expression
		Spread   []bool
		// Metadata is fixed inline storage; absent fields are not own properties.
		Metadata []Field
	}

	// FunctionLength reads a proven bound closure's runtime source arity, without running program code.
	FunctionLength struct {
		Function Expression
		Optional bool
	}

	// Length is array.length.
	Length struct {
		Array Expression

		// Optional is array?.length: undefined, a number | undefined, where the array is.
		Optional bool
	}

	// StringFromCodes is String.fromCharCode(...Codes), or String.fromCodePoint when CodePoints is
	// set: a string of the UTF-16 units, or of the code points, the numbers name.
	StringFromCodes struct {
		Codes      []Expression
		CodePoints bool

		// Spread, when set, is the codes instead, as an array of numbers: fromCharCode(...codes).
		Spread Expression
	}

	// MathCall is Math.<Function>(...), on numbers.
	MathCall struct {
		Function  string
		Arguments []Expression

		// Spread, when set, is the arguments instead, as an array of numbers: Math.max(...values).
		Spread Expression
	}

	// NumberCall is Number.<Function>(...): parseInt (text, and a radix perhaps left out), parseFloat
	// (text), and isNaN, isFinite, isInteger and isSafeInteger (a number).
	NumberCall struct {
		Function  string
		Arguments []Expression
	}

	// ToFixed is Value.toFixed(Digits).
	ToFixed struct{ Value, Digits Expression }

	// NumberFormat is Value.toExponential(Argument), Value.toPrecision(Argument) or
	// Value.toString(Argument), the radix, as Method says. Argument is nil when the call has none,
	// which means something of its own to each (the shortest digits, String(Value), and radix 10).
	NumberFormat struct {
		Method   string
		Value    Expression
		Argument Expression
	}

	// Undefined is undefined where a reference goes: an object, an array or a string that may be
	// missing (Tree | undefined), held as a null pointer. Of is the reference it stands in for, a
	// string where a string | undefined is returned, and an object when it isn't set.
	Undefined struct{ Of Type }

	// IsUndefined is Value === undefined, for a reference that may be missing.
	IsUndefined struct{ Value Expression }

	// ArrayPush is Array.push(Value): it appends and is the new length.
	ArrayPush struct {
		Array   Expression
		Value   Expression
		Element Type
		// Site is which write of the program this is, for the cycle finder (lowering keeps the type of
		// what it writes into), or 0 when nothing recorded one.
		Site int
	}

	// Unwrap is a Maybe pair the checker has proven present (narrowed), as what it holds. A narrowing
	// outlives a call that assigns the variable again (the checker doesn't look inside the call), so
	// it's checked, in both backends: undefined there panics.
	Unwrap struct {
		Value  Expression
		Proven bool
	}

	// Defined is a reference the checker narrowed undefined out of, checked for the same reason as
	// Unwrap: undefined there panics with Message. Where the value is about to be read through a
	// property, Message is the TypeError JavaScript throws there, so the check is what Node does.
	Defined struct {
		Null    bool
		Value   Expression
		Message string
	}

	// MaybeOf is a number or a boolean where Of, its Maybe pair, goes: Value, present, or undefined
	// when Value is nil.
	MaybeOf struct {
		Value Expression
		Of    Type
	}

	// MaybeToString is String(Value) for a Maybe pair: what it holds, written as String() writes it,
	// or "undefined".
	MaybeToString struct{ Value Expression }

	// Box is Value where a Union goes: a number boxed, a boolean as its box, a reference as itself.
	Box struct{ Value Expression }

	// Narrow is a Union the checker has proven to be one member (by typeof, ===, or assignment), as
	// that member's type To, which may be a Maybe pair (number | undefined, out of string | number |
	// undefined).
	Narrow struct {
		Value   Expression
		To      Type
		Checked bool
		Message string
		// ReferencesMessage, on a checked narrow to a Record, is a second test after the first: the record
		// holds its values as references, so each one reads as a Union, or it stops with these words. A
		// record's value kind is fixed when it's made (natively its shape's adamic_field_kind, on the
		// JavaScript backend its adamicRecords mark), so no later write can move it. lower's dictionary view
		// asks it (cast_dictionary_view.go); "" asks nothing.
		ReferencesMessage string
	}

	// TypeOf is typeof Value: "number", "string", "boolean", "undefined", "object" or "function".
	TypeOf struct {
		Value Expression
		// Null says a present value's `NULL` pointer is null. An absent lookup slot is still undefined.
		Null bool
	}

	// MakeError is an Error with Message and an optional Name (nil means "Error").
	MakeError struct{ Message, Name Expression }

	// WeakOf is Value, a reference, kept weakly: the handle to it, made if it has none yet, or
	// undefined when Value is.
	WeakOf struct{ Value Expression }

	// WeakTarget is what a Weak value points to, as To: undefined once the target is freed. Present
	// is a read the checker narrowed to present, which panics natively if the target was freed since
	// (JavaScript would still have it; docs/memory.md).
	WeakTarget struct {
		Value   Expression
		To      Type
		Present bool
	}

	// UnionToString is String(Value) for a Union whose members are numbers, booleans, strings and
	// undefined, each written as String() writes it.
	UnionToString struct{ Value Expression }

	// Coalesce is Value ?? Fallback: Value when it's present, and otherwise Fallback, evaluated only
	// then. With Panic set instead of Fallback, it's Value ?? panic(Panic).
	Coalesce struct {
		Value    Expression
		Fallback Expression
		Panic    Expression
		Of       Type
	}

	// StringLength is string.length, in UTF-16 code units.
	StringLength struct {
		Value Expression

		// Optional is text?.length: undefined, a number | undefined, where the string is.
		Optional bool
	}

	// CharCodeAt is string.charCodeAt(Index): a UTF-16 code unit, or NaN.
	CharCodeAt struct{ Value, Index Expression }

	// Trim is string.trim().
	Trim struct{ Value Expression }

	// StringCall is one of a string's methods with JavaScript's meaning: slice, codePointAt,
	// padStart, padEnd, repeat, indexOf, lastIndexOf, includes, startsWith, endsWith, split,
	// trimStart, trimEnd, at (a string, or undefined: a null reference), replace and replaceAll
	// with a string pattern, toUpperCase and toLowerCase, and normalize (its form filled in). Arguments are as written;
	// lowering filled in any default.
	StringCall struct {
		Method    string
		Value     Expression
		Arguments []Expression
	}

	// CodePoints is [...string]: an array of its code points, each a string.
	CodePoints struct{ Value Expression }

	// CheckedCast is value as Member, where value is a discriminated union and Member some of its
	// members: the discriminant Field must hold one of Allowed, or the program panics with Message,
	// in both backends (docs/0.1.md, decision 5).
	CheckedCast struct {
		ViewContract ViewContractID

		CheckedFields bool
		Value         Expression
		Field         string
		FieldType     Type
		Allowed       []Expression
		Message       string
	}

	// ArrayIndex is array[index]: the element, or undefined when index isn't one of the array's (a
	// null reference, or a Maybe pair). Relative is array.at(index), where a negative index counts
	// from the end and a fraction truncates.
	ArrayIndex struct {
		Array, Index Expression
		Element      Type
		Relative     bool
		Optional     bool // array?.[index], skipping the index when the receiver is missing
	}

	// ArraySearch is array.indexOf(Value), with ===, and array.includes(Value), with SameValueZero,
	// which finds NaN.
	ArraySearch struct {
		Array, Value Expression
		From         Expression
		Element      Type
		Includes     bool
		Last         bool
	}

	// ArraySplice is array.splice(Start, Count, ...Items): Count perhaps left out (everything after
	// Start), and what's removed, a new array.
	ArraySplice struct {
		GraphTypes          []int
		ProgramRegion       bool
		Array, Start, Count Expression
		Items               []Expression
		Element             Type
		// Site is which write of the program this is, for the cycle finder (lowering keeps the type of
		// what it writes into), or 0 when nothing recorded one.
		Site int
	}

	// ArrayFill is array.fill(Value, Start, End), Start and End perhaps nil (left out); in place, and
	// the array. With Array nil, it's new Array(Length).fill(Value): a new array, every element Value.
	ArrayFill struct {
		GraphTypes                       []int
		ProgramRegion                    bool
		Array, Length, Value, Start, End Expression
		Element                          Type
		// Site is which write of the program this is, for the cycle finder (lowering keeps the type of
		// what it writes into), or 0 when nothing recorded one.
		Site int
	}

	// ArrayFrom is Array.from({ length: Length }, Callback): a new array of Length elements (ToLength,
	// and more than 2^32 - 1 throws Node's RangeError, ir/array_length.go), each the callback's result called with
	// undefined and its index, in order. First is the type of the callback's first parameter, which
	// undefined is passed as (0 when it has none).
	ArrayFrom struct {
		GraphTypes       []int
		ProgramRegion    bool
		CallbackType     int
		Length, Callback Expression
		Element, First   Type
	}

	// ArrayReverse is array.reverse(): in place, and the array.
	ArrayReverse struct{ Array Expression }

	// ArrayConcat is array.concat(Others...): a new array of every one's elements, in order. Each of
	// Others is an array of the same elements. Element is the new array's element type.
	ArrayConcat struct {
		GraphTypes    []int
		ProgramRegion bool
		Array         Expression
		Others        []Expression
		Element       Type
	}

	// ArrayReduce is array.reduce(Callback, Initial): the callback called per element with what it
	// last returned (Initial the first time), the element, its index and the array, read and skipped
	// as ArrayVisit does. Result is Initial's type, and the callback's.
	ArrayReduce struct {
		ElementCheck             *ViewElementCheck
		CallbackType             int
		Array, Callback, Initial Expression
		Element, Result          Type

		// InitialTypeID and ArrayTypeID are lowering's numbers for Initial's checker types and Array's, or
		// 0 where it named none: what the cycle finder judges a callback whose targets are Unknown is
		// handed by (lower's graphFlows, #x490w4a).
		InitialTypeID, ArrayTypeID int
	}

	// StringIndex is string[index]: the UTF-16 code unit there, as a string, or undefined when index
	// isn't one of the string's (a null reference).
	StringIndex struct{ Value, Index Expression }

	// ArrayPop is array.pop(): the last element, removed, or undefined when there's none (a null
	// reference, or a Maybe pair).
	ArrayPop struct {
		Array   Expression
		Element Type
	}

	// MakeClosure makes a closure of a function, capturing the cells of its Environment.
	MakeClosure struct {
		Function      int
		ProgramRegion bool
	}

	// BoundClosure snapshots a target, receiver and fixed arguments in the ordinary
	// captured cells of Function. It has fresh identity and no canonical cache.
	BoundClosure struct {
		Fixed         int // Number of arguments captured after thisArg, including excess arguments.
		Function      int
		GraphTypes    []int
		ProgramRegion bool
	}

	// BoundMethod resolves Object.Name once, before evaluating Fixed. Factory
	// captures the resolved closure arm, Object and Fixed in ordinary cells.
	BoundMethod struct {
		Object   Expression
		Name     string
		Optional bool
		Fixed    []Expression
		Factory  int
	}

	// CallClosure calls a function value. Returns is its result type, 0 for void.
	CallClosure struct {
		// Direct identifies canonical sibling code sharing Closure as its environment.
		Direct       int
		Bound        bool   // call the target and receiver kept by the current bound closure
		BoundName    string // class method name, for result ownership on the kept code arm
		Closure      Expression
		Arguments    []Expression
		Spread       []bool
		FunctionType int
		Returns      Type

		// ArgumentTypeIDs is lowering's number for each argument's checker types, in order, or 0 where
		// it named none, a spread's among them: what the cycle finder judges an argument to a function
		// value whose targets are Unknown by (lower's graphFlows, #x490w4a). Shorter than Arguments
		// where a call was made without it.
		ArgumentTypeIDs []int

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

	// ArrayMap is array.map(callback): a new array of the callback's results, each called with the
	// element, its index and the array.
	ArrayMap struct {
		ElementCheck  *ViewElementCheck
		GraphTypes    []int
		ProgramRegion bool
		CallbackType  int
		Array         Expression
		Callback      Expression
		Element       Type
		Result        Type
	}

	// ArrayVisit is one of the array methods that call a function per element, in order, with the
	// element, its index and the array. The length is read once before the first call.
	// Searches Get removed indices as undefined; the other visits skip them.
	// Returns is what the callback returns, 0 for nothing; every
	// method but forEach requires a boolean.
	ArrayVisit struct {
		ElementCheck  *ViewElementCheck
		GraphTypes    []int
		ProgramRegion bool
		// SearchFirst and SearchUndefined preserve the callback's declared value contract.
		// SearchElementName names the checker type in a failed search call.
		// SearchNull preserves a present null when boxing nullable-reference storage.
		SearchNull        bool
		SearchFirst       Type
		SearchUndefined   bool
		SearchElementName string
		CallbackType      int
		Method            string
		Array             Expression
		Callback          Expression
		Element           Type
		Returns           Type
	}

	// MapEntries is [...map]: an array of [key, value] pairs, each a tuple, an object whose fields
	// are named "0" and "1". PairGraphTypes is the pair's own tuple type, which plans each pair by
	// itself: a pair can reach a graph slot while the array it came in is dropped, or while the map
	// is no graph member (#dps0kp6).
	MapEntries struct {
		GraphTypes         []int
		PairGraphTypes     []int
		ProgramRegion      bool
		Map                Expression
		KeyType, ValueType Type
	}

	// ArraySlice is array.slice(start, end), either argument perhaps left out. Element is the new
	// array's element type.
	ArraySlice struct {
		GraphTypes    []int
		ProgramRegion bool
		Array         Expression
		Arguments     []Expression
		Element       Type
	}

	// ArraySort is array.sort(comparator): one of the module's functions (Comparator), or a function
	// value (Callback, when it isn't nil). It sorts in place, stably, and is the array.
	ArraySort struct {
		CallbackType int
		Array        Expression
		Comparator   int
		Callback     Expression
		Element      Type
	}

	// MapNew is new Map(), or new Map([[key, value], ...]) with the pairs written out.
	MapNew struct {
		GraphTypes    []int
		ProgramRegion bool
		Key, Value    Type
		Entries       [][2]Expression

		// Pairs, when it's set, is an array of [key, value] tuples the map is made from instead, each
		// set in order: new Map(pairs), or new Map(otherMap) through its entries.
		Pairs Expression
	}

	// MapKeys and MapValues are [...map.keys()] and [...map.values()]: new arrays, in insertion order.
	MapKeys struct {
		GraphTypes    []int
		ProgramRegion bool
		Map           Expression
		Key           Type
	}
	MapValues struct {
		GraphTypes    []int
		ProgramRegion bool
		Map           Expression
		Value         Type
	}

	// MapClear is map.clear() and set.clear(), which is void.
	MapClear struct{ Map Expression }

	// MapForEach is map.forEach(Callback), called with each value, its key and the map, and
	// set.forEach(Callback) (Set), with each element twice and the set, in insertion order and live as
	// for...of is. Returns is what the callback returns, 0 for nothing; forEach itself is void.
	MapForEach struct {
		CallbackType  int
		Map, Callback Expression
		Key, Value    Type
		Set           bool
		Returns       Type
	}

	// MapGet is map.get(Key): the value, or undefined (a null reference, or a Maybe pair).
	MapGet struct {
		Map, Key  Expression
		KeyType   Type
		ValueType Type
	}

	// MapSet is map.set(Key, Value), which is the map.
	MapSet struct {
		Map, Key, Value Expression
		KeyType         Type
		ValueType       Type
		// Site is which write of the program this is, for the cycle finder (lowering keeps the type of
		// what it writes into), or 0 when nothing recorded one.
		Site int
	}

	// MapHas is map.has(Key), and MapDelete map.delete(Key).
	MapHas struct {
		Map, Key Expression
		KeyType  Type
	}
	MapDelete struct {
		Map, Key Expression
		KeyType  Type
	}

	// SetNew is new Set(), or new Set(Values), an array of the elements, each added in order.
	SetNew struct {
		GraphTypes    []int
		ProgramRegion bool
		Element       Type
		Values        Expression
	}

	// SetAdd is set.add(Value), which is the set. An element it already has keeps its place. has,
	// delete and size are a Map's (MapHas, MapDelete, MapSize).
	SetAdd struct {
		Set, Value Expression
		Element    Type
		// Site is which write of the program this is, for the cycle finder (lowering keeps the type of
		// what it writes into), or 0 when nothing recorded one.
		Site int
	}

	// SetValues is [...set]: a new array of its elements, in order.
	SetValues struct {
		GraphTypes    []int
		ProgramRegion bool
		Set           Expression
		Element       Type
	}

	// MapSize is map.size.
	MapSize struct{ Map Expression }

	// HasOwn is object.hasOwnProperty(Key): whether one of the object's own fields has that name.
	// The method lives on Object's prototype, which a shape does not store, so it is not a read of a
	// field named hasOwnProperty.
	HasOwn struct {
		Object Expression
		Key    Expression
	}

	// ArrayJoin is Array.join(Separator), writing each element as String() would.
	ArrayJoin struct {
		Array     Expression
		Separator Expression
		Element   Type
		Depth     int
	}

	// ParallelMap is structured fork-join; the callback takes item then index.
	// Its proof belongs to lowering and its native scheduling belongs to the runtime.
	ParallelMap struct {
		// Site identifies one instantiated parallel boundary for ownership validation.
		Site int
		// Moved is set by lowering only after proving exclusive, disjoint item
		// graphs and consuming the source binding. Native skips item/result sharing.
		Moved       bool
		Items, Work Expression
		// Shared includes immutable reference globals read by the task's call graph.
		// They are marking roots, not extra evaluations in the sequential witness.
		Shared []Expression
		Result Type
	}

	// ReadTextFile is readTextFile(Path) from 'adamic': the file's bytes decoded as UTF-8 the way
	// Node's readFileSync(path, 'utf8') decodes them, in { kind: 'Ok', text }, or what went wrong in
	// { kind: 'Error', message }, a message in Adamic's own words.
	ReadTextFile struct{ Path Expression }

	// ProgramArguments is programArguments() from 'adamic': a new array of the arguments after the
	// program, as process.argv.slice(2) is.
	ProgramArguments struct{}

	// Utf8Length is utf8Length(Text) from 'adamic', and Utf8At utf8At(Text, Index): the text's UTF-8,
	// read in place.
	Utf8Length struct{ Text Expression }
	Utf8At     struct{ Text, Index Expression }

	// WriteTextFile is writeTextFile(Path, Text) from 'adamic': the file made or emptied, then Text
	// written as UTF-8 the way Node's writeFileSync(path, text) writes it (a lone surrogate as U+FFFD),
	// in { kind: 'Ok' }, or what went wrong in { kind: 'Error', message }.
	WriteTextFile struct{ Path, Text Expression }

	// ReadDirectory is readDirectory(Path) from 'adamic': { kind: 'Ok', names }, the names as Node's
	// readdirSync gives them on the same machine (sorted by their bytes, without . and ..), or
	// { kind: 'Error', message }.
	ReadDirectory struct{ Path Expression }

	// FileStatus is fileStatus(Path) from 'adamic': { kind: 'Ok', type, size, symbolicLink }, the type
	// and size of what Path names, a symbolic link followed, and whether Path is itself one, or
	// { kind: 'Error', message }.
	FileStatus struct{ Path Expression }
)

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

func (InstanceOf) Type() Type  { return Boolean }
func (HasAccessor) Type() Type { return Boolean }

func (NumberConstant) Type() Type  { return Number }
func (BooleanConstant) Type() Type { return Boolean }
func (StringConstant) Type() Type  { return String }
func (NumberToString) Type() Type  { return String }
func (BooleanToString) Type() Type { return String }
func (Concat) Type() Type          { return String }
func (conditional Conditional) Type() Type {
	if conditional.Of != 0 {
		return conditional.Of
	}
	return conditional.WhenTrue.Type()
}
func (ObjectLiteral) Type() Type { return Object }
func (property Property) Type() Type {
	if property.Optional && !property.MethodTruthiness && !property.SlotDefined {
		return Maybe(property.Of)
	}
	return property.Of
}
func (ArrayLiteral) Type() Type { return Array }
func (length Length) Type() Type {
	if length.Optional {
		return MaybeNumber
	}
	return Number
}
func (length FunctionLength) Type() Type {
	if length.Optional {
		return MaybeNumber
	}
	return Number
}
func (MathCall) Type() Type        { return Number }
func (StringFromCodes) Type() Type { return String }

func (call NumberCall) Type() Type {
	if call.Function == "parseInt" || call.Function == "parseFloat" || call.Function == "convert" {
		return Number
	}
	return Boolean
}
func (ToFixed) Type() Type      { return String }
func (NumberFormat) Type() Type { return String }
func (undefined Undefined) Type() Type {
	if undefined.Of != 0 {
		return undefined.Of
	}
	return Object
}
func (IsUndefined) Type() Type       { return Boolean }
func (ArrayPush) Type() Type         { return Number }
func (ArrayJoin) Type() Type         { return String }
func (unwrap Unwrap) Type() Type     { return unwrap.Value.Type().Present() }
func (defined Defined) Type() Type   { return defined.Value.Type() }
func (maybeOf MaybeOf) Type() Type   { return maybeOf.Of }
func (MaybeToString) Type() Type     { return String }
func (Box) Type() Type               { return Union }
func (narrow Narrow) Type() Type     { return narrow.To }
func (TypeOf) Type() Type            { return String }
func (UnionToString) Type() Type     { return String }
func (WeakOf) Type() Type            { return Weak }
func (MakeError) Type() Type         { return Object }
func (target WeakTarget) Type() Type { return target.To }
func (coalesce Coalesce) Type() Type { return coalesce.Of }
func (length StringLength) Type() Type {
	if length.Optional {
		return MaybeNumber
	}
	return Number
}
func (CharCodeAt) Type() Type          { return Number }
func (Trim) Type() Type                { return String }
func (CodePoints) Type() Type          { return Array }
func (StringIndex) Type() Type         { return String }
func (MapEntries) Type() Type          { return Array }
func (BoundMethod) Type() Type         { return Closure }
func (BoundClosure) Type() Type        { return Closure }
func (MakeClosure) Type() Type         { return Closure }
func (CheckedCast) Type() Type         { return Object }
func (closure CallClosure) Type() Type { return closure.Returns }
func (ArrayMap) Type() Type            { return Array }

func (visit ArrayVisit) Type() Type {
	switch visit.Method {
	case "filter":
		return Array
	case "some", "every":
		return Boolean
	case "findIndex", "findLastIndex":
		return Number
	case "find", "findLast":
		return Maybe(visit.Element)
	}
	return 0
}

func (index ArrayIndex) Type() Type { return Maybe(index.Element) }
func (pop ArrayPop) Type() Type     { return Maybe(pop.Element) }
func (ArraySlice) Type() Type       { return Array }

func (search ArraySearch) Type() Type {
	if search.Includes {
		return Boolean
	}
	return Number
}
func (ArrayReverse) Type() Type       { return Array }
func (ArraySplice) Type() Type        { return Array }
func (ArrayFill) Type() Type          { return Array }
func (ArrayFrom) Type() Type          { return Array }
func (ArrayConcat) Type() Type        { return Array }
func (reduce ArrayReduce) Type() Type { return reduce.Result }
func (ArraySort) Type() Type          { return Array }

func (call StringCall) Type() Type {
	switch call.Method {
	case "codePointAt":
		return MaybeNumber
	case "indexOf", "lastIndexOf":
		return Number
	case "includes", "startsWith", "endsWith":
		return Boolean
	case "split":
		return Array
	}
	return String
}
func (ReadTextFile) Type() Type     { return Object }
func (ProgramArguments) Type() Type { return Array }
func (Utf8Length) Type() Type       { return Number }
func (Utf8At) Type() Type           { return Number }
func (WriteTextFile) Type() Type    { return Object }
func (ReadDirectory) Type() Type    { return Object }
func (FileStatus) Type() Type       { return Object }

func (MapNew) Type() Type     { return Map }
func (MapKeys) Type() Type    { return Array }
func (MapValues) Type() Type  { return Array }
func (MapClear) Type() Type   { return 0 }
func (MapForEach) Type() Type { return 0 }
func (SetNew) Type() Type     { return Map }
func (SetAdd) Type() Type     { return Map }
func (SetValues) Type() Type  { return Array }
func (MapSet) Type() Type     { return Map }
func (MapHas) Type() Type     { return Boolean }
func (MapDelete) Type() Type  { return Boolean }
func (MapSize) Type() Type    { return Number }
func (HasOwn) Type() Type     { return Boolean }

func (get MapGet) Type() Type { return Maybe(get.ValueType) }

func (read Read) Type() Type { return read.Of }
func (call Call) Type() Type { return call.Returns }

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

func (unary Unary) Type() Type {
	if unary.Operator == Not {
		return Boolean
	}
	return Number
}

func (binary Binary) Type() Type {
	if (binary.Operator == And || binary.Operator == Or) &&
		binary.Left.Type() == MaybeBoolean &&
		binary.Right.Type() == MaybeBoolean {
		return MaybeBoolean
	}
	switch binary.Operator {
	case Add, Subtract, Multiply, Divide, Remainder, Power, BitAnd, BitOr, BitXor, ShiftLeft, ShiftRight, ShiftRightUnsigned:
		return Number
	case Less, LessOrEqual, Greater, GreaterOrEqual, Equal, NotEqual, And, Or:
		return Boolean
	}
	// An operator neither list names would be typed by a guess, and a wrong guess compiles wrong.
	// Invariant: lowering builds a Binary only of the operators the two lists name; Not, Negate, Plus and BitNot
	// are Unary's.
	panic(fmt.Sprintf("ir: a binary operator %d with no type", binary.Operator))
}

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
		// ViewReceiverTypeID is the checker type of the write's static receiver, as Property's is of a read's, so a
		// write through a checked view is checked and boxed under the same CheckedFieldKey its read is.
		ViewReceiverTypeID int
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

func (program *Program) HasInheritance() bool {
	for _, class := range program.Classes {
		if class.Base != 0 {
			return true
		}
	}
	return false
}

func (ParallelMap) Type() Type { return Array }

// CounterGuard records the loop-entry conditions for a native integer path.
// Dependencies must themselves be in their integer paths. A nil Bound means
// only those dependencies are required; otherwise Bound and Step are pure,
// loop-invariant numeric expressions validated by internal/lower.
type CounterGuard struct {
	Dependencies                 []int
	Bound, Step                  Expression
	Ascending, Inclusive, Square bool
	MaxStep                      float64
}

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
