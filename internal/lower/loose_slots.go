package lower

import (
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
)

// Loose slots (#kaz4pk8). A slot typed unknown or object holds whatever enters it, and its type names
// nothing the cycle finder follows: reachLinks gives such a type no links (cycles.go), so a cycle through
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
// still takes any for a template that holds nothing (cycles.go's deriveTemplate).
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

// looseEntry gathers H at one node (the comment above names the sites). A Program region's discovery
// lowering gathers nothing (looseSlotStop).
func (finder *cycleFinder) looseEntry(node *ast.Node) {
	lowering := finder.l
	if lowering.programDiscovery {
		return
	}
	finder.looseCaughtRoad(node)
	switch node.Kind {
	case ast.KindShorthandPropertyAssignment:
		symbol := lowering.checker.GetShorthandAssignmentValueSymbol(node)
		if symbol == nil || node.Name() == nil {
			return
		}
		source := lowering.checker.GetTypeOfSymbol(symbol)
		object := lowering.slotType(node.Parent)
		if object == nil {
			object = lowering.checker.GetTypeAtLocation(node.Parent)
		}
		target := lowering.checker.GetTypeOfPropertyOfType(object, node.Name().Text())
		if target == nil {
			target = source
		}
		finder.looseEnter(source, target)
		return
	case ast.KindSpreadElement:
		source := lowering.checker.GetTypeAtLocation(node.AsSpreadElement().Expression)
		parent := node.Parent
		switch parent.Kind {
		case ast.KindArrayLiteralExpression:
			target := lowering.slotType(parent)
			if target == nil {
				target = lowering.checker.GetTypeAtLocation(parent)
			}
			finder.looseEnter(source, target)
		case ast.KindCallExpression, ast.KindNewExpression:
			// Which parameters a spread fills isn't known here, so it enters if any of them is loose.
			if signature := lowering.checker.GetResolvedSignature(parent); signature != nil {
				for _, parameter := range signature.Parameters() {
					if finder.holdsLoose(lowering.checker.GetTypeOfSymbol(parameter)) {
						finder.looseHold(source)
						finder.looseKeep(looseReceiver(node), source)
						break
					}
				}
			}
		}
		return
	case ast.KindSpreadAssignment:
		object := lowering.slotType(node.Parent)
		if object == nil {
			object = lowering.checker.GetTypeAtLocation(node.Parent)
		}
		if finder.looseFields(object) {
			finder.looseHold(lowering.checker.GetTypeAtLocation(node.AsSpreadAssignment().Expression))
		}
		return
	case ast.KindThrowStatement:
		if thrown := node.AsThrowStatement().Expression; thrown != nil {
			finder.looseCatch(lowering.checker.GetTypeAtLocation(thrown))
		}
		return
	case ast.KindForOfStatement, ast.KindForInStatement:
		loop := node.AsForInOrOfStatement()
		if loop.Initializer != nil && loop.Initializer.Kind != ast.KindVariableDeclarationList {
			finder.looseEnter(
				lowering.checker.GetTypeAtLocation(loop.Expression),
				lowering.checker.GetTypeAtLocation(loop.Initializer),
			)
		}
		return
	case ast.KindParameter:
		// A parameter property's store is the parameter's value, written at the class's name
		// (parameter_properties.go); its arguments entered H at their calls.
		if parameterProperty(node) &&
			node.Parent != nil &&
			node.Parent.Parent != nil &&
			node.Parent.Parent.Name() != nil {
			if declared := lowering.checker.GetTypeAtLocation(node.Name()); finder.holdsLoose(declared) {
				finder.looseKeep(node.Parent.Parent.Name(), declared)
			}
		}
		return
	}
	if node.Kind == ast.KindParenthesizedExpression || !lowering.isExpression(node) {
		return
	}
	_, source, target := lowering.relationSite(node)
	if source == nil {
		return
	}
	if target == nil {
		if !viewSite(node) {
			return
		}
		target = source
	}
	if !finder.looseEnter(source, target) {
		return
	}
	finder.looseKeep(looseReceiver(node), source)
	finder.looseKeep(finder.looseVariable(node), source)
}

// looseCaughtNames are the members whose call throws or rejects with a value it's handed, now or later
// (looseCaughtRoad): true where a direct call's arguments are what it can throw, false where it hands out
// a function that can (Promise.withResolvers' reject), so any read of it is a road the walk can't follow.
var looseCaughtNames = map[string]bool{"reject": true, "throw": true, "abort": true, "withResolvers": false}

// looseCaughtRoad reads a road into a catch at one node, other than a throw (the comment at the top of this
// file). A member of looseCaughtNames is matched by name alone, a user method's too: its arguments joining
// what's caught only widens it.
//
// The narrowing is sound today because no road loads a program's reference into a caught value: seven
// older stops hold every such road shut (Language on #kaz4pk8 at 03:21Z, J-4dyvf5x, J-212xdwk and
// J-n1gttw4). They are an Error subclass ("a base that isn't a declared class", or "a computed class base"
// for a base written as an expression), new Error with options, a write to an Error's cause ("writing a
// possibly absent optional own field"), a non-Error throw, a non-Error rejection ("Promise rejection with
// a non-Error"), AggregateError (stopped as a non-Error throw), and a host error whose fields hold program
// values. Each of those stops points back here. A head that lifts any
// one reruns Language's u01 to u05 and v01 to v02, this narrowing's stop pins, by the counted build before
// it submits.
func (finder *cycleFinder) looseCaughtRoad(node *ast.Node) {
	lowering := finder.l
	switch node.Kind {
	case ast.KindNewExpression:
		if lowering.isLibraryType(lowering.checker.GetTypeAtLocation(node), "Promise") {
			finder.loose.caughtEvery = true
		}
	case ast.KindCallExpression:
		// node:assert throws a handed Error message as it is: by its declaration where Node's types name it,
		// and by the name assert where nothing resolves.
		callee := ast.SkipParentheses(node.AsCallExpression().Expression)
		if strings.HasPrefix(lowering.nodeLibraryMember(node), "node:assert") ||
			(lowering.symbol(callee) == nil && looseAssertCallee(callee)) {
			finder.loose.caughtEvery = true
		}
		// A plain name in looseCaughtNames called directly, reject(x) through an executor's or a then's
		// parameter, is read as the member form is.
		if ast.IsIdentifier(callee) {
			if forwards, named := looseCaughtNames[callee.Text()]; named {
				if !forwards {
					finder.loose.caughtEvery = true
					return
				}
				for _, argument := range node.AsCallExpression().Arguments.Nodes {
					finder.looseCatch(lowering.checker.GetTypeAtLocation(argument))
				}
			}
		}
	case ast.KindIdentifier:
		// A plain name in looseCaughtNames read other than as a direct call's callee (taken as a value or
		// passed on) can be called later with anything. A declaration's own name, a member's name after a
		// dot (the property form, read above) and a direct call (read at the call) aren't such reads.
		if _, named := looseCaughtNames[node.Text()]; !named || ast.IsDeclarationName(node) {
			return
		}
		site, parent := looseSite(node)
		if parent != nil &&
			parent.Kind == ast.KindPropertyAccessExpression &&
			parent.AsPropertyAccessExpression().Name() == site {
			return
		}
		if parent != nil && parent.Kind == ast.KindCallExpression && parent.AsCallExpression().Expression == site {
			return
		}
		finder.loose.caughtEvery = true
	case ast.KindMethodDeclaration, ast.KindPropertyAssignment, ast.KindPropertyDeclaration, ast.KindShorthandPropertyAssignment:
		// A then the program declares makes a thenable: awaiting it hands then a reject that can be called
		// with anything, under any name, so it's a road the walk can't follow.
		if name := node.Name(); name != nil &&
			(ast.IsIdentifier(name) || ast.IsStringLiteralLike(name)) &&
			name.Text() == "then" {
			finder.loose.caughtEvery = true
		}
		// A shorthand field { reject } passes the name on as a value, which its declaration-name reading
		// above can't see.
		if node.Kind == ast.KindShorthandPropertyAssignment && node.Name() != nil {
			if _, named := looseCaughtNames[node.Name().Text()]; named {
				finder.loose.caughtEvery = true
			}
		}
	case ast.KindPropertyAccessExpression:
		name := node.AsPropertyAccessExpression().Name()
		if name == nil {
			return
		}
		site, parent := looseSite(node)
		called := parent != nil && parent.Kind == ast.KindCallExpression && parent.AsCallExpression().Expression == site
		if name.Text() == "emit" {
			// An EventEmitter throws an 'error' event's argument when no listener is set, so an emit whose
			// event can be 'error', or one taken as a value, is a road the walk can't follow.
			if !called {
				finder.loose.caughtEvery = true
				return
			}
			arguments := parent.AsCallExpression().Arguments.Nodes
			if len(arguments) == 0 || !ast.IsStringLiteralLike(arguments[0]) || arguments[0].Text() == "error" {
				finder.loose.caughtEvery = true
			}
			return
		}
		forwards, named := looseCaughtNames[name.Text()]
		if !named {
			return
		}
		if forwards && called {
			for _, argument := range parent.AsCallExpression().Arguments.Nodes {
				finder.looseCatch(lowering.checker.GetTypeAtLocation(argument))
			}
			return
		}
		finder.loose.caughtEvery = true
	case ast.KindElementAccessExpression:
		if argument := node.AsElementAccessExpression().ArgumentExpression; argument != nil &&
			ast.IsStringLiteralLike(argument) {
			if _, named := looseCaughtNames[argument.Text()]; named || argument.Text() == "emit" {
				finder.loose.caughtEvery = true
			}
		}
	case ast.KindBindingElement:
		name := node.PropertyNameOrName()
		if name != nil && (ast.IsIdentifier(name) || ast.IsStringLiteralLike(name)) {
			if _, named := looseCaughtNames[name.Text()]; named || name.Text() == "emit" {
				finder.loose.caughtEvery = true
			}
		}
	}
}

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

// looseCatch adds a value that can reach a catch to what's caught, and to H, since a catch binding is a
// loose slot; a value that is itself loose makes both every shape.
func (finder *cycleFinder) looseCatch(source *checker.Type) {
	if source == nil {
		return
	}
	if looseSource(source) {
		finder.loose.caughtEvery = true
	}
	finder.loose.caught = append(finder.loose.caught, source)
	finder.looseHold(source)
}

// looseCaught is what a catch binding can hold: every operand looseCatch read, and lib's Error for what the
// runtime and the library throw (a TypeError, a RangeError, a coded host error), whose fields are strings
// beside cause, a loose slot. With no Error to read, what's caught is every shape.
func (finder *cycleFinder) looseCaught() []*checker.Type {
	if !finder.loose.caughtLibrary {
		finder.loose.caughtLibrary = true
		if symbol := finder.l.checker.GetGlobalSymbol("Error", ast.SymbolFlagsInterface, nil); symbol != nil {
			finder.loose.caught = append(finder.loose.caught, finder.l.checker.GetDeclaredTypeOfSymbol(symbol))
		} else {
			finder.loose.caughtEvery = true
		}
	}
	return finder.loose.caught
}

// looseCaughtCell is whether a captured variable is a catch binding judged by what's caught (looseCaught)
// rather than as every shape, which it is whenever every road into a catch is one the walk reads.
func (finder *cycleFinder) looseCaughtCell(local int) bool {
	node := finder.l.localNodes[local]
	return node != nil &&
		node.Parent != nil &&
		node.Parent.Kind == ast.KindVariableDeclaration &&
		node.Parent.Parent != nil &&
		node.Parent.Parent.Kind == ast.KindCatchClause &&
		!finder.loose.caughtEvery
}

// looseEnter adds source to H when target holds a loose slot, and says whether it did.
func (finder *cycleFinder) looseEnter(source, target *checker.Type) bool {
	if source == nil || !finder.holdsLoose(target) {
		return false
	}
	finder.looseHold(source)
	return true
}

// looseHold adds source to H: every shape when it's loose itself.
func (finder *cycleFinder) looseHold(source *checker.Type) {
	if source == nil {
		return
	}
	if looseSource(source) {
		finder.loose.every = true
		return
	}
	if finder.loose.entered[source] {
		return
	}
	if finder.loose.entered == nil {
		finder.loose.entered = map[*checker.Type]bool{}
	}
	finder.loose.entered[source] = true
	finder.loose.entries = append(finder.loose.entries, source)
}

// looseKeep keeps source as what's written at key, a write's site node or a variable's name.
func (finder *cycleFinder) looseKeep(key *ast.Node, source *checker.Type) {
	if key == nil || source == nil {
		return
	}
	if finder.loose.sources == nil {
		finder.loose.sources = map[*ast.Node][]*checker.Type{}
	}
	finder.loose.sources[key] = append(finder.loose.sources[key], source)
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

// looseVariable is the declared name of the variable node is written into, a declaration's initializer,
// a parameter's default or an assignment's right, as lowering keeps a local's node (noteLocal), or nil.
func (finder *cycleFinder) looseVariable(node *ast.Node) *ast.Node {
	site, parent := looseSite(node)
	if parent == nil {
		return nil
	}
	switch parent.Kind {
	case ast.KindVariableDeclaration:
		if parent.AsVariableDeclaration().Initializer == site {
			return parent.Name()
		}
	case ast.KindParameter:
		if parent.AsParameterDeclaration().Initializer == site {
			return parent.Name()
		}
	case ast.KindBinaryExpression:
		binary := parent.AsBinaryExpression()
		left := ast.SkipParentheses(binary.Left)
		if binary.Right != site ||
			!ast.IsIdentifier(left) ||
			(binary.OperatorToken.Kind != ast.KindEqualsToken && !logicalAssignment(binary.OperatorToken.Kind)) {
			return nil
		}
		if symbol := finder.l.checker.GetSymbolAtLocation(left); symbol != nil && symbol.ValueDeclaration != nil {
			return symbol.ValueDeclaration.Name()
		}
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
	if proven.Flags()&(checker.TypeFlagsUnknown|checker.TypeFlagsNonPrimitive|checker.TypeFlagsAny|checker.TypeFlagsInstantiableNonPrimitive) != 0 {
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

// holdsLoose is whether a value seen as the type lands in a loose slot: unknown or object, through unions
// and intersections, and through what a container holds (the comment at the top of this file). An
// object's own fields are slots of their own, judged where they're written or initialized, so they
// aren't looked through.
func (finder *cycleFinder) holdsLoose(proven *checker.Type) bool {
	if proven == nil {
		return false
	}
	if value, ok := finder.loose.targets[proven]; ok {
		return value
	}
	if finder.loose.targets == nil {
		finder.loose.targets = map[*checker.Type]bool{}
	}
	// A type met again while it's judged adds nothing on that road; another road decides.
	finder.loose.targets[proven] = false
	value := finder.deriveHoldsLoose(proven)
	finder.loose.targets[proven] = value
	return value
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

func (finder *cycleFinder) deriveHoldsLoose(proven *checker.Type) bool {
	flags := proven.Flags()
	if looseNode(proven) {
		return true
	}
	if flags&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0 {
		for _, member := range proven.Types() {
			if finder.holdsLoose(member) {
				return true
			}
		}
		return false
	}
	if flags&checker.TypeFlagsObject == 0 {
		return false
	}
	if element := finder.l.recordElement(proven); element != nil && finder.holdsLoose(element) {
		return true
	}
	if proven.ObjectFlags()&checker.ObjectFlagsReference != 0 {
		arguments := finder.l.checker.GetTypeArguments(proven)
		if len(arguments) > 1 && finder.l.isLibraryType(proven, looseIterators...) {
			arguments = arguments[:1]
		}
		for _, argument := range arguments {
			if finder.holdsLoose(argument) {
				return true
			}
		}
	}
	for _, info := range finder.l.checker.GetIndexInfosOfType(proven) {
		if finder.holdsLoose(info.ValueType()) {
			return true
		}
	}
	return false
}

// looseFields is whether an object spread into a value seen as the type can land in a loose slot: the
// type holds one, or a field of it does.
func (finder *cycleFinder) looseFields(proven *checker.Type) bool {
	if proven == nil {
		return false
	}
	if finder.holdsLoose(proven) {
		return true
	}
	members := []*checker.Type{proven}
	if proven.Flags()&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0 {
		members = proven.Types()
	}
	for _, member := range members {
		if member.Flags()&checker.TypeFlagsObject == 0 {
			continue
		}
		for _, property := range finder.l.checker.GetPropertiesOfType(member) {
			if finder.holdsLoose(finder.l.checker.GetTypeOfSymbol(property)) {
				return true
			}
		}
	}
	return false
}

// looseCellEvery is whether a captured variable typed loose can hold values no site looseEntry reads put
// there: anything but a variable a declaration statement declares (a parameter's argument may come from a
// callback's caller, a loop or destructured binding's from what it reads), so it holds every shape. A
// catch binding is judged by what's caught instead (looseCaughtCell), unless that's every shape.
func (finder *cycleFinder) looseCellEvery(local int) bool {
	proven := finder.l.localTypes[local]
	if proven == nil || !finder.holdsLoose(proven) || finder.looseCaughtCell(local) {
		return false
	}
	node := finder.l.localNodes[local]
	if node == nil || node.Parent == nil || node.Parent.Kind != ast.KindVariableDeclaration {
		return true
	}
	list := node.Parent.Parent
	return list == nil ||
		list.Kind != ast.KindVariableDeclarationList ||
		list.Parent == nil ||
		list.Parent.Kind != ast.KindVariableStatement
}

// looseLinks is what a loose type on a path links to: every type in H, or every shape when H is.
func (finder *cycleFinder) looseLinks() []cycleNode {
	if finder.loose.every {
		return finder.looseAll()
	}
	links := []cycleNode{}
	for _, entered := range finder.loose.entries {
		links = append(links, cycleNode{proven: entered})
	}
	return links
}

// looseAll is every type a value can be: each type the program uses, each shape, each function value's
// type (which links to the cells it captured) and each type in H.
func (finder *cycleFinder) looseAll() []cycleNode {
	if finder.loose.everything != nil && finder.loose.everythingShapes == len(finder.shapes) {
		return finder.loose.everything
	}
	all := []cycleNode{}
	included := map[*checker.Type]bool{}
	add := func(proven *checker.Type) {
		if proven != nil && !included[proven] {
			included[proven] = true
			all = append(all, cycleNode{proven: proven})
		}
	}
	for _, proven := range finder.seen {
		add(proven)
	}
	for _, shape := range finder.shapes {
		add(shape)
	}
	for _, closure := range finder.l.closureRecords {
		add(closure.proven)
	}
	for _, entered := range finder.loose.entries {
		add(entered)
	}
	finder.loose.everything, finder.loose.everythingShapes = all, len(finder.shapes)
	return all
}

// looseLinksOf is where reaching goes from a node with H linked in.
func (finder *cycleFinder) looseLinksOf(node cycleNode) []cycleNode {
	if node.proven != nil && !finder.weak(node.proven) && looseNode(node.proven) {
		return finder.looseLinks()
	}
	if finder.loose.edges == nil || finder.loose.edgeShapes != len(finder.shapes) {
		finder.loose.edges = map[cycleNode][]cycleNode{}
		finder.loose.edgeShapes = len(finder.shapes)
	}
	links, ok := finder.loose.edges[node]
	if !ok {
		links = finder.reachLinks(node)
		finder.loose.edges[node] = links
	}
	if node.cell != 0 && finder.looseCellEvery(node.cell-1) {
		return append(append([]cycleNode{}, links...), finder.looseAll()...)
	}
	if node.cell != 0 && finder.looseCaughtCell(node.cell-1) {
		// A catch binding's cell holds what's caught, lib's Error included, beside H.
		caught := append([]cycleNode{}, links...)
		for _, each := range finder.looseCaught() {
			caught = append(caught, cycleNode{proven: each})
		}
		return caught
	}
	return links
}

// looseArrived is whether reaching has come to target, as reaches judges it: the cell itself, or a type
// one value could be seen as both.
func (finder *cycleFinder) looseArrived(node, target cycleNode) bool {
	if node.proven != nil {
		node.proven = finder.literalType(node.proven)
	}
	return (node.cell != 0 && node == target) || (node.proven != nil &&
		!finder.weak(node.proven) &&
		!finder.template(node.proven) &&
		node.proven.Flags()&checker.TypeFlagsObject != 0 &&
		target.proven != nil &&
		finder.related(node.proven, target.proven))
}

// looseReaches reports whether a value of the type, every shape when it's loose itself, can reach target
// with H linked in.
func (finder *cycleFinder) looseReaches(value *checker.Type, target cycleNode) bool {
	start := []cycleNode{{proven: value}}
	if looseSource(value) {
		// Every shape includes the holder itself, so a value that can be anything reaches it at once.
		if target.proven != nil {
			return true
		}
		start = finder.looseAll()
	}
	// A start that is the target already, as a holder among every shape is, needs no search.
	for _, node := range start {
		if finder.looseArrived(node, target) {
			return true
		}
	}
	visited := map[cycleNode]bool{}
	queue := append([]cycleNode{}, start...)
	for len(queue) != 0 {
		node := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if node.proven != nil {
			node.proven = finder.literalType(node.proven)
		}
		if visited[node] {
			continue
		}
		visited[node] = true
		if finder.looseArrived(node, target) {
			return true
		}
		queue = append(queue, finder.looseLinksOf(node)...)
	}
	return false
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
		}
		break
	}
	switch unwrapped.Type() {
	case ir.Number, ir.Boolean, ir.String, ir.MaybeNumber, ir.MaybeBoolean:
		return true
	}
	return false
}

// noteLooseInit keeps each field, element or entry of a literal lowering just made, read in the
// instantiation being lowered, for the stop to judge once H is whole; the stop keeps only those that land
// in a loose slot. A literal is made as the slot it's written into, unless that slot is loose itself,
// where it keeps its own type.
func (lowering *lowering) noteLooseInit(node *ast.Node) {
	holderOf := func() (*checker.Type, *checker.Type) {
		own := lowering.concrete(lowering.checker.GetTypeAtLocation(node))
		if slot := lowering.slotType(node); slot != nil {
			if slot = lowering.concrete(lowering.checker.GetNonNullableType(slot)); !looseSource(slot) {
				return slot, own
			}
		}
		return own, own
	}
	note := func(holder, slot *checker.Type, value, at *ast.Node, field string) {
		lowering.looseInits = append(lowering.looseInits, looseInit{
			holder: holder,
			slot:   slot,
			value:  lowering.concrete(lowering.checker.GetTypeAtLocation(value)),
			node:   at,
			field:  field,
		})
	}
	switch node.Kind {
	case ast.KindObjectLiteralExpression:
		holder, own := holderOf()
		for _, property := range node.AsObjectLiteralExpression().Properties.Nodes {
			var value *ast.Node
			switch property.Kind {
			case ast.KindPropertyAssignment:
				value = property.AsPropertyAssignment().Initializer
			case ast.KindShorthandPropertyAssignment:
				value = property.Name()
			case ast.KindSpreadAssignment:
				// A spread can fill any field, so it lands in a loose slot if the literal has one.
				note(holder, nil, property.AsSpreadAssignment().Expression, property, "...")
				continue
			default:
				continue
			}
			if value == nil {
				continue
			}
			if property.Name() == nil || property.Name().Kind == ast.KindComputedPropertyName {
				note(holder, nil, value, property, "[]")
				continue
			}
			key := property.Name().Text()
			slot := lowering.checker.GetTypeOfPropertyOfType(holder, key)
			if slot == nil {
				slot = lowering.checker.GetTypeOfPropertyOfType(own, key)
			}
			if slot == nil {
				for _, info := range lowering.checker.GetIndexInfosOfType(holder) {
					slot = info.ValueType()
				}
			}
			note(holder, slot, value, property, key)
		}
	case ast.KindArrayLiteralExpression:
		holder, _ := holderOf()
		arguments := []*checker.Type{}
		if holder.Flags()&checker.TypeFlagsObject != 0 &&
			holder.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
			(lowering.isArrayType(holder) || checker.IsTupleType(holder)) {
			arguments = lowering.checker.GetTypeArguments(holder)
		}
		for index, element := range node.AsArrayLiteralExpression().Elements.Nodes {
			var slot *checker.Type
			if len(arguments) > 0 {
				slot = arguments[min(index, len(arguments)-1)]
			}
			if element.Kind == ast.KindSpreadElement {
				element = element.AsSpreadElement().Expression
			}
			note(holder, slot, element, element, "")
		}
	case ast.KindNewExpression:
		holder := lowering.concrete(lowering.checker.GetTypeAtLocation(node))
		arguments := node.AsNewExpression().Arguments
		if arguments == nil || len(arguments.Nodes) == 0 || !lowering.isLibraryType(holder, "Map", "Set") {
			return
		}
		for _, argument := range lowering.checker.GetTypeArguments(holder) {
			note(holder, argument, arguments.Nodes[0], node, "")
		}
	}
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

// looseSlotStop judges the program's loose slots (the comment at the top of this file): H is gathered first,
// from looseEntry's sites and every literal's loose initialization, then each entry is judged against it.
// A Program region's discovery lowering neither gathers nor judges: the lowering after it judges every
// write, and H's checker queries in discovery changed what that lowering made (PlainReceivers' validity,
// J-x0szpve), since both share one checker.
func (finder *cycleFinder) looseSlotStop() error {
	if finder.l.programDiscovery {
		return nil
	}
	inits := []looseInit{}
	for _, made := range finder.l.looseInits {
		if made.slot != nil && !finder.holdsLoose(made.slot) {
			continue
		}
		if made.slot == nil && !finder.looseFields(made.holder) && !finder.holdsLoose(made.holder) {
			continue
		}
		finder.looseHold(made.value)
		inits = append(inits, made)
	}
	// H is whole now: each value entering a loose slot is judged against it.
	return finder.looseEntryStop(inits)
}

// looseEntryStop judges every value entering a loose slot against H: each write, each captured variable
// and each literal's initialization, and the first that can reach back stops. A first-link lowering's run
// gathers each stop and judges the next entry (cycleFinder.stop).
func (finder *cycleFinder) looseEntryStop(inits []looseInit) error {
	lowering := finder.l
	// What's caught is read whole, lib's Error included, before anything is judged by it, in a program with
	// a captured catch binding typed loose, the only one that asks.
	for local, declared := range lowering.result.Locals {
		if declared.Captured &&
			!declared.Global &&
			lowering.localTypes[local] != nil &&
			finder.holdsLoose(lowering.localTypes[local]) &&
			finder.looseCaughtCell(local) {
			finder.looseCaught()
			break
		}
	}
	// The writes are walked from the IR as it stands, where a trapped unit's code is its stub, so no write a
	// trapped unit made is met here, and none is passed over: one whose site lies in a trapped unit is live code,
	// a helper kept for its live owners among them, and a pass-over would drop a live unit's judgment (#nxb3xh1).
	writes := finder.looseWrites()
	for _, write := range writes {
		if write.value != nil && looseScalar(write.value) {
			continue
		}
		sources := write.sources
		if len(sources) == 0 {
			// No site this walk read names the value (a library loop's own write): the slot's own type stands
			// in, which reaches whatever H holds.
			sources = []*checker.Type{write.slot}
		}
		target := cycleNode{proven: write.holder}
		if write.cell != 0 {
			target = cycleNode{cell: write.cell}
		}
		for _, source := range sources {
			if source == nil || viewPairScalar(source) || !finder.looseReaches(source, target) {
				continue
			}
			if write.cell != 0 && lowering.closedFrameInput(write.cell-1) {
				// A closed frame input is proven not to close a cycle, as the seeds take it (graph_types.go).
				continue
			}
			if stop := write.stop(write.what +
				", written a value of type " +
				lowering.checker.TypeToString(source) +
				" that can reach back to " +
				looseBack(lowering, write) +
				" through what a value held as unknown or object can be: " +
				looseStopWords); finder.stop(stop, true) {
				return stop
			}
			// A write stops once, at its first source that reaches back.
			break
		}
	}
	for local, declared := range lowering.result.Locals {
		if !declared.Captured ||
			declared.Global ||
			lowering.localTypes[local] == nil ||
			!finder.holdsLoose(lowering.localTypes[local]) ||
			!finder.looseCaughtCell(local) ||
			lowering.closedFrameInput(local) {
			continue
		}
		for _, caught := range finder.looseCaught() {
			if !finder.looseReaches(caught, cycleNode{cell: local + 1}) {
				continue
			}
			what := "'" +
				declared.Name +
				"', a catch binding a function value captures, of type " +
				lowering.checker.TypeToString(lowering.localTypes[local]) +
				", which can hold a caught value of type " +
				lowering.checker.TypeToString(caught) +
				" that can reach its own cell back through what a value held as unknown or object can be: " +
				looseStopWords
			var stop error = &NotYet{Where: lowering.result.Source, What: what}
			if node := lowering.localNodes[local]; node != nil {
				stop = lowering.notYet(node, what)
			}
			if finder.stop(stop, true) {
				return stop
			}
			// A catch binding stops once, at the first caught value that reaches it back.
			break
		}
	}
	for local, declared := range lowering.result.Locals {
		if !declared.Captured ||
			declared.Global ||
			!finder.looseCellEvery(local) ||
			!finder.looseReaches(lowering.localTypes[local], cycleNode{cell: local + 1}) ||
			lowering.closedFrameInput(local) {
			continue
		}
		// The table holds a trapped unit's locals too, whose cells its stub never makes, so a first-link lowering
		// passes over a variable declared inside one (isJsonEqual's b on tsc, an Echo, #nxb3xh1). A live unit's
		// variable is judged whatever a trapped unit's code did with it.
		if lowering.firstLinkSkips(lowering.localNodes[local]) {
			continue
		}
		what := "'" +
			declared.Name +
			"', a variable a function value captures, of type " +
			lowering.checker.TypeToString(lowering.localTypes[local]) +
			", bound to whatever its callers or what it reads hand it, which can reach its own cell back through what a value held as unknown or object can be: " +
			looseStopWords
		var stop error = &NotYet{Where: lowering.result.Source, What: what}
		if node := lowering.localNodes[local]; node != nil {
			stop = lowering.notYet(node, what)
		}
		if finder.stop(stop, true) {
			return stop
		}
	}
	for _, made := range inits {
		// The initializations are noted while lowering (l.looseInits), a trapped unit's literals among them, whose
		// code its stub replaced, so a first-link lowering passes over one made inside a trapped unit: on tsc,
		// checkAccessorSpreads trapped executeCommandLineWorker at its spread into ParsedCommandLine
		// (executeCommandLine.ts:730:19), and this loop met the same spread, an Echo that abandoned the judgment
		// (#nxb3xh1). Its value still entered H (looseSlotStop), left wide on purpose: more of H only refuses more,
		// so it fails closed. A live unit's literal is judged whatever a trapped unit hands it.
		if lowering.firstLinkSkips(made.node) {
			continue
		}
		if made.value == nil ||
			viewPairScalar(made.value) ||
			!finder.looseReaches(made.value, cycleNode{proven: made.holder}) {
			continue
		}
		slot := "a slot typed unknown or object"
		if made.slot != nil {
			slot = lowering.checker.TypeToString(made.slot)
		}
		if stop := lowering.notYet(made.node, looseInitWhat(lowering, made)+
			", of type "+
			slot+
			", initialized with a value of type "+
			lowering.checker.TypeToString(made.value)+
			" that can reach back to the "+
			lowering.checker.TypeToString(made.holder)+
			" holding it through what a value held as unknown or object can be: "+
			looseStopWords); finder.stop(stop, true) {
			return stop
		}
	}
	return nil
}

// looseBack names what a write can reach back to: the holder, or the variable's own cell.
func looseBack(lowering *lowering, write looseWrite) string {
	if write.cell != 0 {
		return "its own cell"
	}
	return "the " + lowering.checker.TypeToString(write.holder) + " holding it"
}

// looseWrites is every value an IR node writes into a loose slot, by its Site, and every value a
// captured variable typed loose is declared or assigned: the same nodes fresh.go judges writes by, a
// field (SetProperty), an element (SetIndex, ArrayPush, ArrayFill, ArraySplice), a Map's key and value
// (MapSet), a Set's element (SetAdd) and a record's value (RecordCall's set and defineHidden,
// RecordCoalesce).
func (finder *cycleFinder) looseWrites() []looseWrite {
	lowering := finder.l
	writes := []looseWrite{}
	add := func(site int, value ir.Expression, slot func(*checker.Type) (*checker.Type, string)) {
		if site <= 0 || site > len(lowering.writeSites) {
			return
		}
		written := lowering.writeSites[site-1]
		holder := written.holder
		if holder == nil {
			// The three writes lowering made with no holder (libraryArraySyntheticWriteSite,
			// libraryIteratorArray, libraryOptionalNumbers) write into what their call makes.
			holder = lowering.concrete(lowering.checker.GetTypeAtLocation(written.node))
		}
		if holder == nil || finder.template(holder) {
			return
		}
		proven, what := slot(holder)
		if proven == nil || finder.weak(proven) || !finder.holdsLoose(proven) {
			return
		}
		node := written.node
		writes = append(writes, looseWrite{
			holder:  holder,
			slot:    proven,
			value:   value,
			sources: finder.loose.sources[node],
			what:    what,
			stop: func(what string) error {
				return lowering.notYet(node, what)
			},
		})
	}
	field := func(name string) func(*checker.Type) (*checker.Type, string) {
		return func(holder *checker.Type) (*checker.Type, string) {
			for _, declared := range finder.fields(holder) {
				if lowering.cycleFieldMatches(holder, declared.Name, name) {
					return lowering.checker.GetTypeOfSymbol(declared), lowering.checker.TypeToString(holder) +
						"." +
						lowering.cycleFieldName(declared) +
						", a field of type " +
						lowering.checker.TypeToString(lowering.checker.GetTypeOfSymbol(declared))
				}
			}
			if element := lowering.recordElement(holder); element != nil {
				return element, "the values of " + lowering.checker.TypeToString(holder)
			}
			return nil, ""
		}
	}
	argument := func(index int, kind string) func(*checker.Type) (*checker.Type, string) {
		return func(holder *checker.Type) (*checker.Type, string) {
			if element := lowering.recordElement(holder); element != nil {
				return element, "the values of " + lowering.checker.TypeToString(holder)
			}
			arguments := finder.graphArguments(holder)
			if index >= len(arguments) {
				return nil, ""
			}
			if checker.IsTupleType(holder) && kind == "the elements" {
				// A tuple's positions are judged as one: whichever holds a loose slot.
				for _, each := range arguments[index:] {
					if finder.holdsLoose(each) {
						return each, kind + " of " + lowering.checker.TypeToString(holder)
					}
				}
			}
			// Any other reference's argument is its own slot alone. A holderless write into what an iteration
			// collects takes the iterable's type (iterationArrayWriteSite), whose first argument is the yield
			// type, the element written; a Generator's TReturn and TNext are no slot.
			return arguments[index], kind + " of " + lowering.checker.TypeToString(holder)
		}
	}
	visit := func(node any) bool {
		switch write := node.(type) {
		case ir.SetProperty:
			add(write.Site, write.Value, field(write.Name))
		case ir.SetIndex:
			add(write.Site, write.Value, argument(0, "the elements"))
		case ir.ArrayPush:
			add(write.Site, write.Value, argument(0, "the elements"))
		case ir.ArrayFill:
			add(write.Site, write.Value, argument(0, "the elements"))
		case ir.ArraySplice:
			for _, item := range write.Items {
				add(write.Site, item, argument(0, "the elements"))
			}
		case ir.MapSet:
			add(write.Site, write.Key, argument(0, "the keys"))
			add(write.Site, write.Value, argument(1, "the values"))
		case ir.SetAdd:
			add(write.Site, write.Value, argument(0, "the elements"))
		case ir.RecordCall:
			if (write.Method == "set" || write.Method == "defineHidden") && len(write.Arguments) == 3 {
				add(write.Site, write.Arguments[2], argument(0, "the values"))
			}
		case ir.RecordCoalesce:
			add(write.Site, write.Value, argument(0, "the values"))
		case ir.Declare:
			if write.Value != nil {
				finder.looseCellWrite(&writes, write.Local, write.Value)
			}
		case ir.Assign:
			finder.looseCellWrite(&writes, write.Local, write.Value)
		}
		return true
	}
	walk(lowering.result.Main, visit)
	for _, function := range lowering.result.Functions {
		walk(function.Body, visit)
	}
	return writes
}

// looseCellWrite adds a value written into a captured variable typed loose that a declaration statement
// declares; any other such variable is judged whole (looseCellEvery).
// Mutates: writes is the caller's list of loose writes, which this adds the variable's write to.
func (finder *cycleFinder) looseCellWrite(writes *[]looseWrite, local int, value ir.Expression) {
	lowering := finder.l
	if local < 0 || local >= len(lowering.result.Locals) {
		return
	}
	declared := lowering.result.Locals[local]
	proven := lowering.localTypes[local]
	if !declared.Captured ||
		declared.Global ||
		proven == nil ||
		finder.weak(proven) ||
		!finder.holdsLoose(proven) ||
		finder.looseCellEvery(local) {
		return
	}
	node := lowering.localNodes[local]
	*writes = append(*writes, looseWrite{
		slot:    proven,
		value:   value,
		sources: finder.loose.sources[node],
		cell:    local + 1,
		what: "'" +
			declared.Name +
			"', a variable a function value captures, of type " +
			lowering.checker.TypeToString(proven),
		stop: func(what string) error {
			if node != nil {
				return lowering.notYet(node, what)
			}
			return &NotYet{Where: lowering.result.Source, What: what}
		},
	})
}
