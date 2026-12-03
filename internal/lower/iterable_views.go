package lower

import (
	"fmt"
	"slices"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
)

// A slot typed Iterable<T> or IterableIterator<T> is held as an object (as a union for
// Iterable<string>, which a string fits too), and nothing in the type says which object: an array, a
// generator, a string, a Map itself or a program's own iterator all fit it, and each steps
// differently. A union-held view reads its slot through a checked unbox, the loud backstop should
// this proof ever be wrong. tsc's mapIterator and mapDefinedIterator take one and are handed a
// collection's iterator (`jsxOptionMap.entries()`, `fileInfos.keys()`), so a for-of over such a slot
// lowers as that iterator's own loop (libraryForOfIterator), and is proven after lowering, when every
// call that can reach the slot is in, to be handed nothing else (#qk8rztp S2b-1b, Lower's ruling on q1).
//
// The proof asks the allocation graph the view passes use (ReachingAllocations) which values reach the
// iterated expression, with an entry hook that stops the flow at the first value that isn't a road
// (a read, a call's result, a conditional's arm, a box, a narrowing, a cast). A collection's iterator,
// ir.CollectionIterator, is the one listed kind. Anything else the flow ends at is an origin the proof
// can't name, and the view is NotYet: a field, a literal, the parameter of a function used as a value
// or of an object literal's method (whose callers the graph doesn't see), a call with no known target.
// The hook stops at a field rather than projecting through it, so no projection depth bound is ever
// reached. An array, a Map or a Set gets this far only handed straight into a program function's
// Iterable<T> parameter, through IterableOf, a named origin too (iterable_builtins.go, #8vcnjma);
// anywhere else, going where a structural type is held, it stops at its site (shape_fit.go).
//
// Every origin must hold its step's value as the view reads it, decided here and never converted in
// the step: number for a Map's values() read as Iterable<number>, and for an entries() pair, its key
// and its value as the tuple's two elements are held.

// iterableView is one for-of forOf lowered as a view: where it stops if unproven, the value it steps,
// how it reads each step, the function its loop is in, and the local its loop holds the iterator in
// (viewLoop), -1 when it can't be named. A hand view is one hand-driven `x.next()` instead
// (handNextView), which has no loop: its origins are proven the same way, and where a generator feeds
// its parameter, its nexts are rewritten into IteratorNext (handView).
type iterableView struct {
	where    *ast.Node
	iterated ir.Expression
	held     iterableElement
	function int
	holder   int
	hand     bool
}

// iterableElement is how a step's value is held: element, and when it is a [key, value] pair, how the
// pair holds each half. A view's pair says how its T, a two-element tuple, holds them. An origin's
// says an entries() iterator makes the pair each step, holding the collection's key and value as the
// collection does.
type iterableElement struct {
	element    ir.Type
	pair       bool
	key, value ir.Type
}

// iterableOrigin is a value the proof's flow stopped at: a collection's iterator, held as it says, a
// generator's call handed in through IterableOf (generator is its function plus one), held as it
// yields, a Map, a Set or an array handed in through IterableOf (builtin is its Of, set says a Map-held
// one is a Set, and site is its IterableOf's), held as a for-of over it steps (#8vcnjma), or anything
// else, by its kind.
type iterableOrigin struct {
	name       string
	collection bool
	generator  int
	builtin    ir.Type
	set        bool
	site       int
	held       iterableElement
}

// viewLoop notes, once forOf has lowered a view's loop, the function it is in and the local that
// holds its iterator, which the loop's block declares first (libraryForOfIterator), so that
// checkIterableViews can rewrite a loop a generator feeds into its dispatch.
func (lowering *lowering) viewLoop(
	view int,
	statements []ir.Statement,
	libraryForOfIteratorError error,
) ([]ir.Statement, error) {
	if libraryForOfIteratorError != nil {
		return nil, libraryForOfIteratorError
	}
	lowering.iterableViews[view].function = lowering.functionIndex
	lowering.iterableViews[view].holder = -1
	if len(statements) == 1 {
		if block, isBlock := statements[0].(ir.Block); isBlock && len(block.Body) == 2 {
			if declared, isDeclare := block.Body[0].(ir.Declare); isDeclare {
				lowering.iterableViews[view].holder = declared.Local
			}
		}
	}
	return statements, nil
}

// handDrivenNext reports whether a call is a hand-driven `x.next()` over a view: the direct call of
// lib's next, with no `?.` and no parentheses around the callee, on a bare name typed the
// library's Iterable<T> or IterableIterator<T> (or either `| undefined`, narrowed), held as an object,
// that names a parameter (Adamic's (a) on #qk8rztp S2c-2). A detached next (`const n = x.next`,
// `x.next.call`, a passed `x.next`) is no call of it, so the library-member guard still refuses it;
// a call with an argument is one, which callClosure stops not yet; and that the parameter is the function's own and its
// every origin a collection's iterator or a generator's call is proven after lowering (handNextView,
// checkIterableViews).
func (lowering *lowering) handDrivenNext(node *ast.Node) bool {
	call := node.AsCallExpression()
	if call.QuestionDotToken != nil || call.Expression.Kind != ast.KindPropertyAccessExpression {
		return false
	}
	callee := call.Expression
	access := callee.AsPropertyAccessExpression()
	if access.QuestionDotToken != nil ||
		callee.Flags&ast.NodeFlagsOptionalChain != 0 ||
		callee.Name().Text() != "next" ||
		!ast.IsIdentifier(access.Expression) {
		return false
	}
	if !lowering.inheritedLibraryMember(callee) {
		return false
	}
	if _, isView := lowering.iterableViewElement(access.Expression); !isView {
		return false
	}
	if held, known := lowering.representation(
		lowering.checker.GetTypeAtLocation(access.Expression),
	); !known || held != ir.Object {
		return false
	}
	symbol := lowering.symbol(access.Expression)
	if symbol == nil {
		return false
	}
	for _, declaration := range symbol.Declarations {
		if declaration.Kind != ast.KindParameter {
			return false
		}
	}
	return len(symbol.Declarations) == 1
}

// handNextView records a hand-driven next's receiver as a view, once callClosure has lowered the
// callee: a read, through the narrowing's ir.Defined or not (iterableViewRead), of one of the
// function's own parameters. A parameter of an enclosing function, read from a closure, is no view,
// and is refused as main refuses any library next.
func (lowering *lowering) handNextView(node *ast.Node, closure ir.Expression) error {
	callee := node.AsCallExpression().Expression
	property, isProperty := closure.(ir.Property)
	if !isProperty {
		return lowering.prototypeRead(callee, "next")
	}
	read, isRead := iterableViewRead(property.Object)
	if !isRead || lowering.function == nil || !slices.Contains(lowering.function.Parameters, read.Local) {
		return lowering.prototypeRead(callee, "next")
	}
	held, _ := lowering.iterableViewElement(callee.AsPropertyAccessExpression().Expression)
	lowering.iterableViews = append(lowering.iterableViews, iterableView{
		where:    node,
		iterated: property.Object,
		held:     held,
		function: lowering.functionIndex,
		holder:   -1,
		hand:     true,
	})
	return nil
}

// generatorOrigin is how a generator's call handed in through IterableOf holds what it steps: what
// its function yields, and for a [key, value] tuple, how the tuple holds each half
// (generatorPairTypes, read from what the call yields, never the declared iterator type).
func (lowering *lowering) generatorOrigin(of ir.IterableOf) iterableOrigin {
	_, stored := storedGeneratorMove(of.Value)
	if (!makesGenerator(of.Value) && !stored) || of.Site < 1 || of.Site > len(lowering.generatorArguments) {
		return iterableOrigin{name: "a generator seen as an object other than by its own call"}
	}
	// A direct call has the one target it names: a module generator's, or a nested one's through
	// its carrier (#qk8rztp S3a).
	var targets []int
	switch call := of.Value.(type) {
	case ir.Call:
		if call.Virtual == 0 {
			targets = lowering.result.CallTargets(call)
		}
	case ir.CallClosure:
		targets = []int{call.Direct - 1}
	case ir.Read:
		// A stored generator's one read (#qk8rztp S2c-4-1): its local's one Declare is the call of
		// the generator its site recorded (storedGenerator).
		targets = []int{lowering.generatorArguments[of.Site-1].generator}
	}
	if len(targets) != 1 {
		return iterableOrigin{name: "a generator seen as an object other than by its own call"}
	}
	generator := targets[0]
	argument := lowering.generatorArguments[of.Site-1]
	held := iterableElement{element: lowering.result.Functions[generator].Yields}
	if argument.pair {
		held.pair, held.key, held.value = true, argument.key, argument.value
	}
	return iterableOrigin{
		name:      "a generator from " + lowering.result.Functions[generator].Name + "()",
		generator: generator + 1,
		held:      held,
	}
}

// iterableViewElement says whether a for-of's iterated value is typed the library's Iterable<T> or
// IterableIterator<T>, with T held in one boxed slot, and how T is held. TReturn and TNext don't
// matter to a for-of: it drops the return value and sends nothing.
func (lowering *lowering) iterableViewElement(iterated *ast.Node) (iterableElement, bool) {
	proven := lowering.checker.GetNonNullableType(lowering.concrete(lowering.checker.GetTypeAtLocation(iterated)))
	if !lowering.isLibraryType(proven, "Iterable", "IterableIterator") {
		return iterableElement{}, false
	}
	arguments := lowering.typeArguments(proven)
	if len(arguments) == 0 {
		return iterableElement{}, false
	}
	yielded := lowering.concrete(arguments[0])
	element, known := lowering.representation(yielded)
	if !known || !boxedSlot(element) {
		return iterableElement{}, false
	}
	held := iterableElement{element: element}
	if checker.IsTupleType(yielded) {
		if halves := lowering.typeArguments(yielded); len(halves) == 2 {
			key, keyKnown := lowering.representation(halves[0])
			value, valueKnown := lowering.representation(halves[1])
			if keyKnown && valueKnown {
				held.pair, held.key, held.value = true, key, value
			}
		}
	}
	return held, true
}

// collectionOrigin is how a collection's iterator holds what it steps: runtime/map_set.c's
// collection_next gives a key for keys() and for any Set, a value for a Map's values(), and for
// entries() a pair it makes of the key and the value.
func collectionOrigin(iterator ir.CollectionIterator) iterableOrigin {
	collection := "a Map's "
	if iterator.Set {
		collection = "a Set's "
	}
	origin := iterableOrigin{name: collection + iterator.Part + "()", collection: true}
	switch {
	case iterator.Part == "entries":
		origin.held = iterableElement{element: ir.Object, pair: true, key: iterator.Key, value: iterator.Value}
	case iterator.Part == "keys" || iterator.Set:
		origin.held = iterableElement{element: iterator.Key}
	default:
		origin.held = iterableElement{element: iterator.Value}
	}
	return origin
}

// readsAs says whether a view reading its steps as view reads an origin's steps, held as held, as
// they are: the same element, and for a pair the origin makes, the same key and value the view's
// tuple reads.
func (held iterableElement) readsAs(view iterableElement) bool {
	if held.element != view.element {
		return false
	}
	return !held.pair || view.pair && held.key == view.key && held.value == view.value
}

// checkIterableViews proves every view forOf lowered, or stops at the first it can't.
func (lowering *lowering) checkIterableViews() error {
	if len(lowering.iterableViews) == 0 && len(lowering.generatorArguments) == 0 {
		return nil
	}
	// A parameter stepped by hand is read only by its no-argument nexts and undefined tests (Adamic's
	// ruling on #qk8rztp S2c-2a, Compiler's must): a for-of beside them would step the same iterator,
	// and may close it, in an interleaving nothing has held to Node, so it stops not yet.
	hands := map[int]bool{}
	for _, view := range lowering.iterableViews {
		if lowering.firstLinkSkips(view.where) {
			continue
		}
		if read, isRead := iterableViewRead(view.iterated); isRead && view.hand {
			hands[read.Local] = true
		}
	}
	for _, view := range lowering.iterableViews {
		if lowering.firstLinkSkips(view.where) {
			continue
		}
		if read, isRead := iterableViewRead(view.iterated); isRead && !view.hand && hands[read.Local] {
			return lowering.notYet(
				view.where,
				"a for-of beside a hand-driven next() over the same parameter (#qk8rztp S2c-2a)",
			)
		}
	}
	if checkGeneratorArgumentsError := lowering.checkGeneratorArguments(); checkGeneratorArgumentsError != nil {
		return checkGeneratorArgumentsError
	}
	// A collection view's keys() becomes a collection's iterator before any view below is proven, so a
	// for-of over it, forEachKey's, sees the iterator it is (#8vcnjma).
	if checkCollectionViewsError := lowering.checkCollectionViews(); checkCollectionViewsError != nil {
		return checkCollectionViewsError
	}
	var origins []iterableOrigin
	numbered := map[iterableOrigin]int{}
	// The sites the hook gives are positive, so no allocation's (which are negative) is one of them.
	site := func(origin iterableOrigin) int {
		if number, seen := numbered[origin]; seen {
			return number
		}
		origins = append(origins, origin)
		numbered[origin] = len(origins)
		return len(origins)
	}
	// A parameter's hand views share its origins, since each proves the parameter's read, so the
	// first a generator feeds rewrites every next on it, and the rest find it done.
	handed := map[int]bool{}
	// The proof's own graph, which lets a nested function only ever called directly take its
	// parameters from its calls, as a module function does (onlyCalledDirectly, #qk8rztp S3c-1).
	graph := lowering.iterableViewFlowGraph(lowering.result)
	graph.entry = lowering.iterableOriginEntry(site)
	for index, view := range lowering.iterableViews {
		// A first-link lowering's trapped unit left its view here, its loop gone to the trap
		// (first_link_units.go's firstLinkSkips).
		if lowering.firstLinkSkips(view.where) {
			continue
		}
		// A view read where the checker narrowed undefined out is ir.Defined over the read
		// (narrowed.go's defined), which passes the value through or panics, so its origins are the
		// read's (#qk8rztp S2c-3). view.iterated itself stays the Defined: the loop's holder is
		// declared with it, keeping the narrowing's `NULL` check, so an undefined this proof missed
		// panics loudly in Defined's words and is never stepped.
		proven := view.iterated
		if viewed, isViewed := iterableViewRead(view.iterated); isViewed {
			proven = viewed
		}
		reaches := graph.ReachingAllocations(proven)
		unproven := slices.Clone(reaches.Reasons)
		var differently []string
		var generators []iterableOrigin
		var builtins []iterableOrigin
		collections := false
		for _, number := range reaches.Sites {
			if number < 1 || number > len(origins) {
				unproven = append(unproven, "an allocation")
				continue
			}
			origin := origins[number-1]
			switch {
			case origin.generator != 0:
				generators = append(generators, origin)
			case origin.builtin != 0:
				// The dispatch's array arm steps it, or the collection arm an iterator made over it as
				// the loop starts (#8vcnjma).
				builtins = append(builtins, origin)
			case origin.collection:
				// The dispatch's collection arm steps it, or the loop itself does when no generator
				// feeds the view.
				collections = true
			default:
				unproven = append(unproven, origin.name)
				continue
			}
			if !origin.held.readsAs(view.held) {
				differently = append(differently, origin.name+" held as "+iterableHeldName(origin.held))
			}
		}
		if reaches.Unknown || len(unproven) != 0 {
			return lowering.notYet(
				view.where,
				"a view over an iterable of unproven origin ("+strings.Join(unproven, "; ")+")",
			)
		}
		// The generator functions a dispatch steps, whose yields must be held alike, asked before how
		// the view reads them so that two origins yielding differently are named as two (#qk8rztp
		// S3c-2). A hand view keeps its one function (handView).
		var functions []int
		if !view.hand && len(generators) != 0 {
			var generatorFunctionsError error
			if functions, generatorFunctionsError = lowering.generatorFunctions(
				view,
				generators,
			); generatorFunctionsError != nil {
				return generatorFunctionsError
			}
		}
		if len(differently) != 0 {
			return lowering.notYet(view.where, "a view over an iterable whose origins yield values held differently ("+
				strings.Join(differently, "; ")+
				", read as "+
				iterableHeldName(view.held)+
				")")
		}
		var builtin builtinDispatch
		if len(builtins) != 0 {
			// generatorParameter has stopped a built-in handed to a parameter stepped by hand already;
			// this says so again where the view is, should a road ever reach one some other way.
			if view.hand {
				return lowering.notYet(
					view.where,
					"a hand-driven next() through a view a Map, a Set or an array feeds (#8vcnjma)",
				)
			}
			var builtinDispatchOfError error
			if builtin, builtinDispatchOfError = lowering.builtinDispatchOf(
				view,
				builtins,
			); builtinDispatchOfError != nil {
				return builtinDispatchOfError
			}
		}
		if view.hand && len(generators) != 0 {
			read, isRead := iterableViewRead(view.iterated)
			if !isRead {
				return fmt.Errorf(
					"lower: compiler bug: the hand-driven next() at %s steps no parameter's read",
					lowering.program.Where(view.where),
				)
			}
			if !handed[read.Local] {
				handed[read.Local] = true
				if handViewError := lowering.handView(view, read.Local, generators, collections); handViewError != nil {
					return handViewError
				}
			}
			continue
		}
		if len(generators) != 0 || len(builtins) != 0 {
			if generatorViewError := lowering.generatorView(index, functions, builtin); generatorViewError != nil {
				return generatorViewError
			}
		}
	}
	return nil
}

// iterableOriginEntry is the proof's entry hook, which numbers each origin by site: a collection's
// iterator, a generator's or a built-in's IterableOf, or any other value, by its kind, where the flow
// stops; a road it goes on through answers 0. checkIterableViews and checkCollectionViews both ask it.
func (lowering *lowering) iterableOriginEntry(site func(iterableOrigin) int) func(ir.Expression) int {
	return func(value ir.Expression) int {
		switch value := value.(type) {
		case ir.CollectionIterator:
			return site(collectionOrigin(value))
		case ir.IterableOf:
			if value.Of != 0 {
				return site(lowering.builtinOrigin(value))
			}
			return site(lowering.generatorOrigin(value))
		case ir.Read, ir.Call, ir.CallClosure, ir.Conditional, ir.Box, ir.Narrow, ir.Unwrap, ir.CheckedCast:
			// A road: the graph follows it to what it holds, or says why it can't.
			return 0
		}
		return site(iterableOrigin{name: "a value made by " + strings.TrimPrefix(fmt.Sprintf("%T", value), "ir.")})
	}
}

// checkGeneratorArguments holds every generator's call a call hands into an Iterable<T> parameter
// to the one-read rule, the rest of Adamic's ruling on #qk8rztp S2c-1 (condition 3) and Lower's (a):
// the parameter belongs to the one body the call calls (iterableCallTarget: a module function's
// ir.Call, or since S3c-1 a nested callee's ir.CallClosure), which doesn't suspend or read
// arguments, no closure captures it, nothing assigns it, and it is read exactly once in the lowered
// program, as a view's for-of over it. The reads are counted in the IR, so a default that names the
// parameter, a capture or a second for-of counts as surely as a read written out; a type position
// reads nothing.
// A parameter typed `Iterable<T> | undefined` is admitted too, held as a nullable object, and its
// undefined tests (undefinedTestOf) are tests, not reads, since they never step or hand on what the
// slot holds (#qk8rztp S2c-3, tsc's firstOrUndefinedIterator). With one read and a direct call,
// nothing but that for-of can ever name the generator, so the for-of's exits closing it and the
// caller letting go of it is the whole of its life.
func (lowering *lowering) checkGeneratorArguments() error {
	views := map[int]int{}
	for index, view := range lowering.iterableViews {
		if lowering.firstLinkSkips(view.where) {
			continue
		}
		if read, isRead := iterableViewRead(view.iterated); isRead && !view.hand {
			views[read.Local] = index
		}
	}
	var failed error
	inspect := func(node any) bool {
		if failed != nil {
			return false
		}
		var call ir.Expression
		var arguments []ir.Expression
		switch made := node.(type) {
		case ir.Call:
			call, arguments = made, made.Arguments
		case ir.CallClosure:
			// A nested callee's call, a sibling's, the parent's or one from a closure in its scope
			// (#qk8rztp S3c-1).
			call, arguments = made, made.Arguments
		}
		for position, argument := range arguments {
			// A Map or a Set handed into a collection view is checkCollectionViews' (#8vcnjma).
			if of, isIterable := argument.(ir.IterableOf); isIterable && !lowering.viewArgument(of) {
				if failed = lowering.generatorParameter(call, position, of, views); failed != nil {
					return false
				}
			}
		}
		return true
	}
	walk(lowering.result.Main, inspect)
	for _, function := range lowering.result.Functions {
		walk(function.Body, inspect)
	}
	return failed
}

// iterableViewRead is the read a view's for-of iterates: a bare ir.Read, or one ir.Defined, one level
// deep, whose value is a bare ir.Read, what a read of a slot the checker narrowed undefined out of
// lowers to, as a nullable parameter's is inside its undefined test (#qk8rztp S2c-3). Any other
// wrapper is no read of a view: the parameter isn't mapped to it, and the proof doesn't see through
// it.
func iterableViewRead(iterated ir.Expression) (ir.Read, bool) {
	bare := iterated
	if defined, isDefined := iterated.(ir.Defined); isDefined {
		bare = defined.Value
	}
	read, isRead := bare.(ir.Read)
	return read, isRead
}

// generatorParameter is checkGeneratorArguments for one generator handed in at one call. A nullable
// parameter must be held as an object, whose undefined is a `NULL` pointer the for-of's test has
// ruled out; `Iterable<string> | undefined` is held as a union, whose undefined is a member the
// dispatch's plain cast wasn't built to meet, so it stays not yet built (#qk8rztp S2c-3).
//
// A parameter stepped by hand instead (#qk8rztp S2c-2b, Lower's count) is read only as the receiver
// of its no-argument nexts (handNextReceiver) and by its undefined tests, any number of either, and
// never by a for-of, which checkIterableViews has stopped beside a next already. The count runs on
// S2c-2a's CallClosure, before handView rewrites it, and every other rule here holds unchanged: with
// no read but its steps and its tests, nothing but the function's own nexts can name the generator.
func (lowering *lowering) generatorParameter(
	call ir.Expression,
	position int,
	of ir.IterableOf,
	views map[int]int,
) error {
	if of.Site < 1 || of.Site > len(lowering.generatorArguments) {
		return fmt.Errorf("lower: compiler bug: a generator seen as an object with no site")
	}
	argument := lowering.generatorArguments[of.Site-1]
	target, isOne := iterableCallTarget(lowering.result, call)
	if !isOne || position >= len(lowering.result.Functions[target].Parameters) {
		return lowering.iterableArgumentNotYet(argument, "passed into a parameter of no one body")
	}
	callee := lowering.result.Functions[target]
	parameter := callee.Parameters[position]
	name := lowering.result.Locals[parameter].Name
	hand := false
	for _, view := range lowering.iterableViews {
		if read, isRead := iterableViewRead(view.iterated); view.hand && isRead && read.Local == parameter {
			hand = true
		}
	}
	if index, isView := views[parameter]; !hand && (!isView || lowering.iterableViews[index].function != target) {
		return lowering.iterableArgumentNotYet(
			argument,
			"passed into the parameter "+name+", whose one use isn't a for-of over it",
		)
	}
	switch {
	case hand && argument.builtin != 0:
		// A hand-driven next() steps a generator or a collection's iterator (ir.IteratorNext), never
		// a Map, a Set or an array itself (#8vcnjma).
		return lowering.iterableArgumentNotYet(
			argument,
			"passed into the parameter "+name+", which its function steps by hand with next()",
		)
	case callee.Suspends():
		return lowering.iterableArgumentNotYet(argument, "passed into a function that suspends")
	case callee.ReadsArguments || callee.ArgumentsCount != 0:
		return lowering.iterableArgumentNotYet(argument, "passed into a function that reads arguments")
	case lowering.result.Locals[parameter].Captured:
		return lowering.iterableArgumentNotYet(argument, "passed into the parameter "+name+", which a closure captures")
	case argument.nullable && lowering.result.Locals[parameter].Type != ir.Object:
		return lowering.iterableArgumentNotYet(
			argument,
			"passed into the parameter "+name+", which may be undefined and is held as a union",
		)
	}
	// Every field that names a local counts, not only Read and Assign: a for-of head, a pattern's
	// binding and a catch write one too (Lower's must), and anything else that names it is a use. An
	// undefined test of the parameter is a node not gone into, so its read isn't counted (#qk8rztp
	// S2c-3), and so, for a parameter stepped by hand, is each of its nexts, its receiver read once
	// whether the narrowing's Defined is over it or not (S2c-2b). Nothing else is exempt.
	var uses localUseCount
	count := func(node any) bool {
		if undefinedTestOf(node, parameter) {
			return false
		}
		if _, isNext := handNextReceiver(node, parameter); hand && isNext {
			return false
		}
		uses.node(node, parameter)
		return true
	}
	walk(lowering.result.Main, count)
	for _, function := range lowering.result.Functions {
		walk(function.Body, count)
	}
	if uses.writes != 0 {
		return lowering.iterableArgumentNotYet(argument, "passed into the parameter "+
			name+
			", which the function writes (an assignment, a for-of head, a pattern or a catch)")
	}
	if uses.named != 0 {
		return lowering.iterableArgumentNotYet(
			argument,
			"passed into the parameter "+name+", which the lowered function names other than by a read",
		)
	}
	if hand && uses.reads != 0 {
		return lowering.iterableArgumentNotYet(argument, fmt.Sprintf(
			"passed into the parameter %s, read %d times where its no-argument nexts and undefined tests are its only uses",
			name,
			uses.reads,
		))
	}
	if !hand && uses.reads != 1 {
		return lowering.iterableArgumentNotYet(argument, fmt.Sprintf(
			"passed into the parameter %s, read %d times where one for-of over it is its only use",
			name,
			uses.reads,
		))
	}
	return nil
}

// iterableCallTarget is the one body a call handing a generator into an Iterable<T> parameter runs:
// a module function's direct ir.Call with no spread, one target by CallTargets; or since S3c-1 a
// nested callee's ir.CallClosure (iterableCallee's nested arm), with no spread, not a bound
// closure's kept call and not optional, only where its ClosureTargets is exactly one function and
// never Unknown, the same "exactly one body" read through the closure graph (Adamic's ruling 2 on
// #qk8rztp S3c, and the void rules' one-read exemption with it). ClosureTargets bounds no
// CallClosure to two functions today; if it ever does, this still answers no. Anything else is no
// one body.
func iterableCallTarget(program *ir.Program, call ir.Expression) (int, bool) {
	switch call := call.(type) {
	case ir.Call:
		if call.Virtual != 0 || len(call.Spread) != 0 {
			return 0, false
		}
		targets := program.CallTargets(call)
		if len(targets) != 1 {
			return 0, false
		}
		return targets[0], true
	case ir.CallClosure:
		if call.Bound || call.Optional || slices.Contains(call.Spread, true) {
			return 0, false
		}
		targets := program.ClosureTargets(call)
		if targets.Unknown || len(targets.Functions) != 1 {
			return 0, false
		}
		return targets.Functions[0], true
	}
	return 0, false
}

// handNextReceiver is the receiver of a hand-driven next() over parameter, as callClosure lowers one
// (handDrivenNext, handNextView): a CallClosure through no direct target, with no argument and no
// spread, whose callee is next read as a method with no `?.`, off the parameter's own read, bare or
// under exactly one ir.Defined, the narrowing a `| undefined` parameter's read gets past its test
// (Lower's ruling 1 on #qk8rztp S2c-2b). A Defined over anything else, a field, a call, another local
// or another Defined, is no next of it, and neither is any other node that holds the read.
func handNextReceiver(node any, parameter int) (ir.Expression, bool) {
	call, isCall := node.(ir.CallClosure)
	if !isCall || call.Direct != 0 || len(call.Arguments) != 0 || len(call.Spread) != 0 {
		return nil, false
	}
	property, isProperty := call.Closure.(ir.Property)
	if !isProperty || property.Name != "next" || !property.Method || property.Optional {
		return nil, false
	}
	receiver := property.Object
	if defined, isDefined := receiver.(ir.Defined); isDefined {
		receiver = defined.Value
	}
	read, isRead := receiver.(ir.Read)
	if !isRead || read.Local != parameter {
		return nil, false
	}
	return property.Object, true
}

// handNextHolds says whether a hand-driven next()'s result can hold a generator's yields, held as of:
// a number, a boolean or a reference, the three kinds the runtime's one builder of a step's result
// makes (map_set.c's adamic_iterator_result). It is an allowlist (Adamic's and Language's ruling 4 on
// #qk8rztp S2c-2b), so a maybe-number, a maybe-boolean, whose one byte read as a pointer would be a
// wrong answer rather than a stop, the null and undefined representations, and anything the
// classifier doesn't name stay not yet built. generatorSignature admits none of them as a yield
// today, so this is the second line, and the runtime's own allowlist the third. A WeakMap or a WeakSet
// is a reference no step's result was ever measured holding (#hcgy751), so it stays out until one is.
func handNextHolds(of ir.Type) bool {
	return (of == ir.Number || of == ir.Boolean || of.IsReference()) && of != ir.WeakCollection
}

// handView admits a hand view a generator feeds (#qk8rztp S2c-2b), a collection's iterator feeding
// it too or not, and rewrites every next on its parameter into IteratorNext: each CallClosure
// handNextReceiver names, in the function the parameter belongs to, keeping its receiver, the
// narrowing's Defined included, so an undefined the proof missed panics in Defined's words. It reads
// the proof checkIterableViews has just made of the view, never a second walk (Lower's and Compiler's
// ruling 2), and stops where the step can't be built: generators of more than one function, since
// the step names the one whose ResumeMayThrow says whether its caller tests for a throw, and a yield
// no result holds (handNextHolds). A view whose origins hold no generator never gets here and keeps
// S2c-2a's CallClosure, so its emitted code doesn't move, and a set the proof can't close stopped
// before it.
func (lowering *lowering) handView(
	view iterableView,
	parameter int,
	generators []iterableOrigin,
	collections bool,
) error {
	function, oneGeneratorFunctionError := lowering.oneGeneratorFunction(view, generators)
	if oneGeneratorFunctionError != nil {
		return oneGeneratorFunctionError
	}
	yields := lowering.result.Functions[function].Yields
	if !handNextHolds(yields) {
		return lowering.notYet(
			view.where,
			"a hand-driven next() through a view a generator feeds whose yields, held as "+
				iterableTypeName(yields)+
				", no step's result holds yet (#qk8rztp S2c-2b)",
		)
	}
	site := lowering.program.Where(view.where)
	rewritten := 0
	rewrite := func(node ir.Node) ir.Node {
		iterator, isNext := handNextReceiver(node, parameter)
		if !isNext {
			return node
		}
		rewritten++
		return ir.IteratorNext{Iterator: iterator, Function: function, Of: yields, Collection: collections, Site: site}
	}
	lowering.result.Functions[view.function].Body = rewriteShapeStatements(
		lowering.result.Functions[view.function].Body,
		rewrite,
	)
	if rewritten == 0 {
		return fmt.Errorf("lower: compiler bug: the hand-driven next() at %s has no next to rewrite", site)
	}
	return nil
}

// generatorView admits a view generators feed, a collection's iterator feeding it too or not, held as
// an object or as a union (Iterable<string>), and rewrites its loop into the dispatch, whose one step
// serves every generator function that feeds it (functions, from generatorFunctions). The step
// resumes through the frame's own code (native adamic_generator_next calls generator->code->resume,
// and JavaScript's next() is the generator's own), so it never asks which function made the frame;
// what it names them for is whether its caller tests for a throw, which it does when any of them may
// leave one (ir.GeneratorNextMayThrow, #qk8rztp S3c-2). Since #8vcnjma it admits a view a Map, a Set
// or an array feeds the same way, with or without a generator (builtin, from builtinDispatchOf).
func (lowering *lowering) generatorView(index int, functions []int, builtin builtinDispatch) error {
	view := lowering.iterableViews[index]
	switch {
	case view.holder < 0 || view.function < 0:
		return fmt.Errorf(
			"lower: compiler bug: the iterable view at %s has no loop to dispatch",
			lowering.program.Where(view.where),
		)
	case len(functions) == 0 && !builtin.arrays && !builtin.collections:
		return fmt.Errorf(
			"lower: compiler bug: the iterable view at %s has generators feeding it and no function of theirs",
			lowering.program.Where(view.where),
		)
	}
	return lowering.dispatchView(view, functions, builtin)
}

// generatorFunctions is every generator function whose frames reach a dispatched view, each once, in
// the order of their indexes, or the stop for two of them whose yields are held differently: the
// dispatch's one step hands its value over as one representation, so each origin's Yields, which is
// that representation and not only the TypeScript type, must be the same (#qk8rztp S3c-2).
func (lowering *lowering) generatorFunctions(view iterableView, generators []iterableOrigin) ([]int, error) {
	var functions []int
	for _, origin := range generators {
		functions = append(functions, origin.generator-1)
	}
	slices.Sort(functions)
	functions = slices.Compact(functions)
	yields := lowering.result.Functions[functions[0]].Yields
	for _, function := range functions[1:] {
		if other := lowering.result.Functions[function].Yields; other != yields {
			return nil, lowering.notYet(view.where, "a view that generators of more than one function feed, yielding "+
				iterableTypeName(yields)+
				" and "+
				iterableTypeName(other)+
				" (#qk8rztp S3c-2)")
		}
	}
	return functions, nil
}

// oneGeneratorFunction is the one generator function whose frames reach a hand view, or the stop for
// one generators of more than one function feed: a hand-driven IteratorNext names the one function
// whose throws it may leave (Lower's seam on #qk8rztp S2c-1). A dispatched view takes every function
// instead (generatorFunctions, #qk8rztp S3c-2).
func (lowering *lowering) oneGeneratorFunction(view iterableView, generators []iterableOrigin) (int, error) {
	for _, other := range generators[1:] {
		if other.generator != generators[0].generator {
			return 0, lowering.notYet(
				view.where,
				"a view that generators of more than one function feed (a step names the one function whose throws it may leave) (#qk8rztp S2c-1)",
			)
		}
	}
	return generators[0].generator - 1, nil
}

// dispatchView rewrites a view's loop, lowered as a collection iterator's (libraryIteratorLoop), into
// its per-step dispatch on what the object is at run time, never its static type (Compiler's
// condition, Lower's (b)). The body is the one forOf lowered, kept as it is, and the step's value is
// assigned to the loop's item, declared at the top of each pass, by whichever arm steps:
//
//   - a generator, by GeneratorNext and GeneratorDone, as forOfGenerator's loop does;
//   - a collection's iterator, by libraryIteratorStep, the collection loop's own step, never a copy
//     (Lower's condition 4);
//   - an array, by index (builtinArrayArm, #8vcnjma);
//   - anything else is a compiler bug said out loud, naming the site, since the proof listed every
//     origin (Lower's condition 5).
//
// A generator's arm is there only when a generator feeds the view, and an array's only when an array
// does. A Map or a Set the view holds never reaches the dispatch: as the loop starts, the view holds a
// collection iterator made over it instead (collectionStart), which the collection's iterator's arm
// steps.
//
// When a generator feeds the view, the block closes what it holds at every way out (ir.Block's
// Closes), so a break, a return, a throw or a jump to an outer label finishes a generator, as Node's
// return() does, and a later pass over it finds it done (Lower's must); a collection's iterator and
// an array have no return(), and the close leaves them as they are. The holder's declaration keeps
// the value forOf gave it, for a nullable parameter an ir.Defined over its read, so the narrowing's
// `NULL` check still runs before any arm (#qk8rztp S2c-3).
func (lowering *lowering) dispatchView(view iterableView, functions []int, builtin builtinDispatch) error {
	held := ir.Read{Local: view.holder, Of: ir.Object}
	var yields ir.Type
	var step ir.Read
	var index ir.Read
	if len(functions) != 0 {
		// generatorFunctions has held every function's yields to the first's.
		yields = lowering.result.Functions[functions[0]].Yields
		step = lowering.libraryLocal(view.function, "generator_step", yields)
	}
	if builtin.arrays {
		index = lowering.libraryLocal(view.function, "index", ir.Number)
	}
	message := "compiler bug: the iterable view at " +
		lowering.program.Where(view.where) +
		" holds a value no arm of its dispatch steps"
	rewritten := false
	rewrite := func(node ir.Node) ir.Node {
		block, isBlock := node.(ir.Block)
		if !isBlock || len(block.Body) != 2 {
			return node
		}
		declared, isDeclare := block.Body[0].(ir.Declare)
		loop, isLoop := block.Body[1].(ir.Loop)
		if !isDeclare || declared.Local != view.holder || !isLoop || len(loop.Body) < 3 {
			return node
		}
		libraryStep, isStep := loop.Body[0].(ir.Declare)
		item, isItem := loop.Body[2].(ir.Declare)
		if !isStep || !isItem {
			return node
		}
		collectionArm, value := libraryIteratorStep(
			held,
			ir.Read{Local: libraryStep.Local, Of: ir.Object},
			lowering.result.Locals[item.Local].Type,
		)
		collectionArm = append(collectionArm, ir.Assign{Local: item.Local, Value: value})
		// The arms, the loud default first and each one before it wrapped around it.
		dispatch := []ir.Statement{ir.Panic{Message: ir.StringConstant{Index: lowering.constant(message)}}}
		if builtin.arrays {
			dispatch = []ir.Statement{ir.If{
				Condition: ir.ArrayIsArray{Value: ir.Box{Value: held}},
				Then:      builtinArrayArm(held, index, item.Local, lowering.result.Locals[item.Local].Type),
				Else:      dispatch,
			}}
		}
		dispatch = []ir.Statement{
			ir.If{Condition: ir.IsCollectionIterator{Value: held}, Then: collectionArm, Else: dispatch},
		}
		if len(functions) != 0 {
			generatorArm := []ir.Statement{
				// The step is tested for a throw before done is read, as forOfGenerator's is.
				ir.Declare{
					Local: step.Local,
					Value: ir.GeneratorNext{Generator: held, Functions: functions, Of: yields},
				},
				ir.If{Condition: ir.GeneratorDone{Generator: held}, Then: []ir.Statement{ir.Break{}}},
				ir.Assign{Local: item.Local, Value: step},
			}
			dispatch = []ir.Statement{ir.If{Condition: ir.IsGenerator{Value: held}, Then: generatorArm, Else: dispatch}}
		}
		loop.Body = append(append([]ir.Statement{ir.Declare{Local: item.Local}}, dispatch...), loop.Body[3:]...)
		if view.iterated.Type() == ir.Union {
			// An Iterable<string> slot is a union, which S2b-1b's arm unboxes through Narrow's checked
			// Object arm, whose tag test would stop on a generator. Here the dispatch is that test: the
			// unbox is a plain pointer cast of the union's reference, whose heap kind IsGenerator and
			// IsCollectionIterator read, and a string or anything else reaches the loud default
			// (Lower's (e) on #qk8rztp). Narrow's Object arm stays as it is for every other caller.
			declared.Value = ir.Narrow{Value: view.iterated, To: ir.Object}
		}
		rewritten = true
		body := []ir.Statement{declared}
		if builtin.collections {
			body = append(body, builtin.collectionStart(view.holder, held, view.held))
		}
		if builtin.arrays {
			body = append(body, ir.Declare{Local: index.Local, Value: ir.NumberConstant{Value: 0}})
		}
		body = append(body, loop)
		if len(functions) == 0 {
			// Nothing a built-in or a collection's iterator holds has a return() to call.
			return ir.Block{Body: body}
		}
		return ir.Block{Body: body, Closes: view.holder + 1}
	}
	lowering.result.Functions[view.function].Body = rewriteShapeStatements(
		lowering.result.Functions[view.function].Body,
		rewrite,
	)
	if !rewritten {
		return fmt.Errorf(
			"lower: compiler bug: the iterable view at %s has no loop to dispatch",
			lowering.program.Where(view.where),
		)
	}
	return nil
}

// iterableHeldName names how a step's value is held, for a stop.
func iterableHeldName(held iterableElement) string {
	if held.pair {
		return "a pair of " + iterableTypeName(held.key) + " and " + iterableTypeName(held.value)
	}
	return iterableTypeName(held.element)
}

func iterableTypeName(of ir.Type) string {
	switch of {
	case ir.Object:
		return "an object"
	case ir.Array:
		return "an array"
	case ir.Map:
		return "a map"
	case ir.Closure:
		return "a function"
	case ir.Record:
		return "a record"
	case ir.Weak:
		return "a weak reference"
	}
	return typeName(of)
}
