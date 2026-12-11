package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// Loose slots (#kaz4pk8). A slot typed unknown or object holds whatever enters it, and its type names
// nothing the cycle finder follows: reachLinks gives such a type no links (cycle_finder.go), so a cycle through
// one was never a seed, never a graph region, and leaked (g13: a.self = a with self: unknown freed 0 of
// 1). Until the finder links these slots (the lift Runtime ruled), a cycle through one stops here, fail
// closed. It's judged in every program, since one whose only cycle runs through a loose slot forms no
// seed and so is never a graph program.
//
// A slot is loose when its type holds unknown or object (holdsLoose): itself, through a union, or
// through what a container holds, an array's, a tuple's, a Map's, a Set's or any reference's type
// arguments, a record's values and an index signature's. An iterator's or a generator's yield type is
// the only one of its type arguments that holds a value (looseIterators): TReturn and TNext are never
// stored, so a Generator<U, void, unknown> holds no loose slot unless U does.
//
// H is what can sit in a loose slot: the type of every value that enters one, read as the checker has it
// where it enters, after instantiation where lowering reads it. Where H is gathered, so a skipped site can
// be found: looseEntry, called on every node of every module from findCycles' walk, reads relationSite's
// sites (void_widening.go), a variable's, a parameter default's and a class field's initializer, an
// assignment (=, ??=, ||= and &&=: a field's, an element's, a record entry's and a variable's write), a
// return and an arrow's body, an argument by the resolved signature's parameter (push, unshift, splice,
// fill, Set's add, Map's set, a parameter property's constructor argument, and any argument bound to a
// parameter typed unknown or object), an object literal's field, an array literal's element, an
// assertion and the implied target; beside them a shorthand field ({ node }), a spread into an array
// literal or an argument list, an object spread, a throw's value (a catch binding typed unknown receives
// it), and a for-of or for-in over an existing variable. A value written where nothing names a slot, an
// untyped literal's field among them, keeps its own type there. noteLooseInit adds each literal field,
// element and entry lowering makes into a loose slot, read in the instantiation being lowered. A value
// that is itself unknown, object, any or a type parameter makes H every shape (looseSlots.every): its type says
// nothing of what it holds. So does a captured variable typed loose whose values don't all arrive by a
// site above: a parameter, a destructured or a loop binding (looseCellEvery).
//
// A catch binding holds what can be caught (#kaz4pk8, Adamic at 03:13Z): every value reaching a catch
// passes a throw, a rejection or a host throw, so a captured catch binding is judged by those operands
// (looseCaught) rather than as every shape. looseCaughtRoad reads them in the same walk: a throw's
// operand, the arguments of a direct call of a member named reject, throw or abort (Promise.reject, a
// generator's or an iterator's throw, an abort's reason, which throwIfAborted or a host rejection throws
// later), and lib's Error for what the runtime and the library throw. A road the walk can't read makes
// what's caught every shape, as before: an operand that is itself loose (a rethrow of a caught value
// among them), any other read of reject, throw, abort or withResolvers (taken as a value, by element
// access or destructured), a Promise made by new, whose executor's reject can be handed anything, a
// then the program declares, since awaiting a thenable hands its then a reject that can be called with
// anything under any name, an emit whose event can be 'error' (an EventEmitter throws its argument when no
// listener is set), and any call into node:assert, which throws a handed Error message as it is. A plain
// name in looseCaughtNames, reject through a parameter, is read as the member form is: called directly, its
// arguments are what's caught, and read any other way (taken as a value, passed on) it's every shape.
// It's built through H, never as
// "a caught value is a plain Error": the binding links to what's caught, and every loose slot inside
// those types (Error's cause first) links to H by the finder's own rule, so whatever a later head lets
// into a thrown value enters H at that write and the catch sees it here unchanged (Runtime, 03:22Z).
//
// Where an any can still reach a store: a library declaration's any (JSON.parse's result, an any callback
// parameter, Function.prototype.call's arguments), and any any an adaptation left in tsc's sources. An
// any value written anywhere makes H every shape, but a slot typed any isn't judged here, and reaching
// still takes any for a template that holds nothing (cycle_finder.go's deriveTemplate).
//
// The stop (looseSlotStop) asks the finder's own question with H linked in: on any path, unknown and
// object link to every type in H (looseLinks), and reaching is otherwise reachLinks', shape candidates and
// all, so a value seen through an upcast where it enters H still brings what it really is. Each value
// entering a loose slot is judged where it enters, by its type: a write (looseWrites, every IR node that
// writes a slot, by its Site), a literal's initialization (looseInits) and a captured variable's
// declaration or assignment. It stops when the value can reach the slot's holder back, or the cell
// itself. No write is excused as fresh: a value entering a loose slot is what H holds, and a cycle it
// closes later at a declared slot is one the finder can't see.
//
// Why a declared slot needs no judgment of its own: a cycle that crosses a loose slot crosses it at some
// value that entered it, and that entry was judged. The entered value's type reaches, through declared
// fields, shape candidates and every other loose slot's H, everything the value can come to hold
// afterwards, including the declared slot that closes the cycle, since that slot's type is on the path. So
// the entry already stopped, however late the declared write that closes the cycle runs (k18). The first
// measured run kept a declared arm beside the entry arm, and the oracle census read nothing it alone
// walled, so it went.
//
// The stop is the fail-closed stand-in for the link. A program that breaks its own cycle by hand before
// the end, as to_primitive/arrays.a and probes.a pop theirs, balances natively, but its cycle is real (the
// runtime frees an array by letting go of each element, with no mark: heap.c's adamic_heap_free_children),
// and reaching can't credit a later pop, so it stops here until H is handed to reachLinks and graphLinks.

// looseStopWords end every loose-slot stop, so its pins can name it. Every stop is a NotYet, never a
// Refused: these are valid programs with no hatch, and the link, #yeep0sx, lowers them (Adamic on #kaz4pk8).
const looseStopWords = "a cycle the cycle finder can't follow through unknown or object (#yeep0sx links these slots)"

// looseSlots is H and what the stop keeps while it judges.
type looseSlots struct {
	// entries are H's types, each once, and every is whether H is every shape.
	entries []*checker.Type
	entered map[*checker.Type]bool
	every   bool
	// sources are the relation sites' values by the node lowering names a write's site at (looseReceiver)
	// or a variable's declared name (looseVariable).
	sources map[*ast.Node][]*checker.Type
	// targets caches holdsLoose.
	targets map[*checker.Type]bool
	// edges caches reachLinks for the stop's own search, valid while shapes holds edgeShapes types.
	edges      map[cycleNode][]cycleNode
	edgeShapes int
	// everything is every type a value can be, valid while shapes holds everythingShapes types.
	everything       []cycleNode
	everythingShapes int
	// caught is what a catch binding can hold (looseCaught), caughtEvery whether a road into a catch the
	// walk can't read makes it every shape, and caughtLibrary whether lib's Error has joined caught.
	caught        []*checker.Type
	caughtEvery   bool
	caughtLibrary bool
}

// looseInit is a literal's field, element or entry lowering made: the literal's type (holder), the
// slot's, the value's, where it is, and the field's name, empty for an element or an entry, "..." for a
// spread and "[]" for a computed name.
type looseInit struct {
	holder *checker.Type
	slot   *checker.Type
	value  *checker.Type
	node   *ast.Node
	field  string
}

// looseCaughtNames are the members whose call throws or rejects with a value it's handed, now or later
// (looseCaughtRoad): true where a direct call's arguments are what it can throw, false where it hands out
// a function that can (Promise.withResolvers' reject), so any read of it is a road the walk can't follow.
var looseCaughtNames = map[string]bool{"reject": true, "throw": true, "abort": true, "withResolvers": false}

// looseAssertCallee is whether an unresolved callee is named assert, or is a member of something named
// assert, as node:assert's are.
func looseAssertCallee(callee *ast.Node) bool {
	switch {
	case ast.IsIdentifier(callee):
		return callee.Text() == "assert"
	case callee.Kind == ast.KindPropertyAccessExpression:
		object := ast.SkipParentheses(callee.AsPropertyAccessExpression().Expression)
		return ast.IsIdentifier(object) && object.Text() == "assert"
	}
	return false
}

// looseSite is node climbed out of its parentheses, and the node it stands in.
func looseSite(node *ast.Node) (*ast.Node, *ast.Node) {
	site := node
	for site.Parent != nil && site.Parent.Kind == ast.KindParenthesizedExpression {
		site = site.Parent
	}
	return site, site.Parent
}

// looseReceiver is the node lowering names as a store's site (writeSite) when node is the value stored:
// the object of an assignment's field or element, the receiver of a method call's argument (push, add,
// set), or the class whose field node initializes. It's nil for any other site.
func looseReceiver(node *ast.Node) *ast.Node {
	site, parent := looseSite(node)
	if parent == nil {
		return nil
	}
	switch parent.Kind {
	case ast.KindBinaryExpression:
		binary := parent.AsBinaryExpression()
		if binary.Right != site ||
			(binary.OperatorToken.Kind != ast.KindEqualsToken && !logicalAssignment(binary.OperatorToken.Kind)) {
			return nil
		}
		return looseAccessed(binary.Left)
	case ast.KindCallExpression:
		call := parent.AsCallExpression()
		if call.Expression == site {
			return nil
		}
		return looseAccessed(call.Expression)
	case ast.KindPropertyDeclaration:
		if parent.AsPropertyDeclaration().Initializer == site && parent.Parent != nil {
			return parent.Parent.Name()
		}
	}
	return nil
}

// looseAccessed is the object a field or element access reads from, or nil for any other node.
func looseAccessed(node *ast.Node) *ast.Node {
	bare := ast.SkipParentheses(node)
	switch bare.Kind {
	case ast.KindPropertyAccessExpression:
		return bare.AsPropertyAccessExpression().Expression
	case ast.KindElementAccessExpression:
		return bare.AsElementAccessExpression().Expression
	}
	return nil
}

// looseNode is whether a type on a reaching path is a loose slot's own, unknown or object, which
// reachLinks doesn't follow.
func looseNode(proven *checker.Type) bool {
	return proven.Flags()&(checker.TypeFlagsUnknown|checker.TypeFlagsNonPrimitive) != 0
}

// looseSource is whether a value of the type says nothing of what it holds: unknown, object, any or a
// type parameter, or a union or intersection with one among its members.
func looseSource(proven *checker.Type) bool {
	if proven == nil {
		return false
	}
	if proven.Flags()&(checker.TypeFlagsUnknown|checker.TypeFlagsNonPrimitive|checker.TypeFlagsAny|
		checker.TypeFlagsInstantiableNonPrimitive) != 0 {
		return true
	}
	if proven.Flags()&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0 {
		for _, member := range proven.Types() {
			if looseSource(member) {
				return true
			}
		}
	}
	return false
}

// looseIterators are the library's iterator and generator types, whose first type argument, the yield
// type, is the only one that holds a value: TReturn ends a step and TNext is what next is handed, and
// neither is stored.
var looseIterators = []string{
	"Generator",
	"AsyncGenerator",
	"Iterator",
	"AsyncIterator",
	"Iterable",
	"AsyncIterable",
	"IterableIterator",
	"AsyncIterableIterator",
	"IteratorObject",
	"AsyncIteratorObject",
}

// looseScalar is whether an IR value holds no reference whatever it's boxed as: a number, a boolean, a
// string, or undefined or null.
func looseScalar(value ir.Expression) bool {
	unwrapped := value
	for {
		switch inner := unwrapped.(type) {
		case ir.Box:
			unwrapped = inner.Value
			continue
		case ir.Narrow:
			unwrapped = inner.Value
			continue
		case ir.Unwrap:
			unwrapped = inner.Value
			continue
		case ir.Defined:
			unwrapped = inner.Value
			continue
		case ir.CheckedCast:
			unwrapped = inner.Value
			continue
		case ir.Undefined, ir.Null:
			return true
		default:
			// Every other value is no wrapper, so its own type decides below.
		}
		break
	}
	switch unwrapped.Type() {
	case ir.Number, ir.Boolean, ir.String, ir.MaybeNumber, ir.MaybeBoolean:
		return true
	}
	return false
}

// looseInitWhat names an initialization for its stop: a field by its name, a spread, a computed field,
// or a container's elements or entries.
func looseInitWhat(lowering *lowering, made looseInit) string {
	holder := lowering.checker.TypeToString(made.holder)
	switch made.field {
	case "":
		return "the elements or entries of " + holder
	case "...":
		return "a spread into " + holder
	case "[]":
		return "a computed field of " + holder
	}
	return holder + "." + made.field + ", a field"
}

// looseWrite is one value entering a loose slot: its holder, the slot's type, the IR value and the
// types the relation sites read for it, where it is and what to call it.
type looseWrite struct {
	holder  *checker.Type
	slot    *checker.Type
	value   ir.Expression
	sources []*checker.Type
	cell    int
	stop    func(string) error
	what    string
}

// looseBack names what a write can reach back to: the holder, or the variable's own cell.
func looseBack(lowering *lowering, write looseWrite) string {
	if write.cell != 0 {
		return "its own cell"
	}
	return "the " + lowering.checker.TypeToString(write.holder) + " holding it"
}
