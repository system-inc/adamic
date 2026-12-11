package lower

import (
	"fmt"
	"slices"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// A built-in Map or Set may be handed where a program function's parameter is held as a collection
// view (Adamic's ruling on #8vcnjma, wave 2): an object type whose every member is one of a Map's or
// a Set's own size, has, keys, forEach and clear. tsc's forEachKey(map: ReadonlyCollection<K>,
// callback) reads `map.keys()` and steps it, and clearMap(map: { forEach: Map<K, T>["forEach"]; clear:
// Map<K, T>["clear"] }, onDeleteValue) calls `map.forEach(onDeleteValue)` and `map.clear()`. Anywhere
// else such a value goes where a structural type is held, it stops (lowering_shape_fit.go). An array never
// reaches a view: it has no size, has or clear, so tsc refuses the call.
//
// It goes in through IterableOf, as wave 1's built-ins do (lowering_iterable_builtins.go), its site marked a
// view's, under the same call rules (argumentParameter at the call, and checkCollectionViews after
// lowering): the parameter belongs to the one body the call calls, no closure captures it, nothing
// writes it, and every read of it is the receiver of one of those members, called with no spread and
// no `?.`. The origin proof is checkIterableViews' own (iterableOriginEntry), and every origin must be
// a Map or a Set handed in that way; a program's own object with the same members keeps the stop.
//
// Each member then becomes the node a direct call on a Map or a Set lowers to, over the parameter seen
// as the map it is: MapHas, MapSize, MapClear, a keys() CollectionIterator, and MapForEach, whose
// callback is held, stepped and let go of as a direct forEach's is. A test of the heap kind
// (ir.IsMapOrSet) at the function's entry stops the program, never steps it, should the proof ever be
// wrong. A Map and a Set share one heap kind natively, and a keys() iterator's tag and forEach's
// callback arguments, (value, key) or (value, value), differ between them, so which a view makes is its
// proof's to say from the static type at each call that hands one in, and a view handed both a Set and
// a Map that calls keys() or forEach stops. A set flag on the runtime's map would lift that stop.

// collectionViewMembers are the members a collection view may declare, each one a Map's and a Set's
// own.
var collectionViewMembers = []string{"size", "has", "keys", "forEach", "clear"}

// collectionViewType reports whether a type is a collection view: an object type with members, every
// one of them in collectionViewMembers, and no call, construct or index signature.
func (lowering *lowering) collectionViewType(proven *checker.Type) bool {
	if proven == nil || proven.Flags()&checker.TypeFlagsObject == 0 {
		return false
	}
	if len(lowering.checker.GetSignaturesOfType(proven, checker.SignatureKindCall)) != 0 ||
		len(lowering.checker.GetSignaturesOfType(proven, checker.SignatureKindConstruct)) != 0 ||
		len(lowering.checker.GetIndexInfosOfType(proven)) != 0 {
		return false
	}
	members := lowering.checker.GetPropertiesOfType(proven)
	if len(members) == 0 {
		return false
	}
	for _, member := range members {
		if !slices.Contains(collectionViewMembers, member.Name()) {
			return false
		}
	}
	return true
}

// collectionViewArgument reports whether a value held as a map is an argument passed straight into a
// program function's parameter declared as a collection view (argumentParameter), whose slot at this
// call is held as an object.
func (lowering *lowering) collectionViewArgument(node *ast.Node, value ir.Expression) bool {
	if value == nil || value.Type() != ir.Map {
		return false
	}
	parameter := lowering.argumentParameter(node)
	if parameter == nil || !lowering.collectionViewType(lowering.checker.GetTypeAtLocation(parameter.Name())) {
		return false
	}
	slot := lowering.slotType(node)
	if slot == nil {
		return false
	}
	held, known := lowering.representation(slot)
	return known && held == ir.Object
}

// collectionViewFits judges a Map or a Set handed where a collection view is held, member by member,
// as containerWhereOtherGoes judges any value against its slot: a key has is asked about goes in as
// the collection's key, a key keys() gives comes out as one, and forEach's callback takes the
// collection's value, its key and the collection itself. size and clear carry nothing. The top isn't
// judged, since the proof after lowering is what admits a collection there, but a container inside a
// key or a value still meets its slot's rule. A member whose shape it can't read stops.
func (lowering *lowering) collectionViewFits(node *ast.Node, contextual *checker.Type) string {
	receiver := lowering.intrinsicReceiverType(node)
	arguments := lowering.typeArguments(receiver)
	var key *checker.Type
	var item *checker.Type
	switch {
	case lowering.isSet(node) && len(arguments) == 1:
		key, item = arguments[0], arguments[0]
	case lowering.isLibraryType(receiver, "Map", "ReadonlyMap") && len(arguments) == 2:
		key, item = arguments[0], arguments[1]
	default:
		return "a Map or a Set whose type doesn't say which, handed where a collection view is held (#8vcnjma)"
	}
	collection := lowering.checker.GetNonNullableType(lowering.concrete(lowering.checker.GetTypeAtLocation(node)))
	for _, member := range lowering.checker.GetPropertiesOfType(lowering.concrete(contextual)) {
		unjudged := "a Map or a Set handed where a collection view's " +
			member.Name() +
			" is held, which isn't judged yet (#8vcnjma)"
		// An optional member is judged as the method it is where it's there, which on a Map or a Set
		// it always is.
		signatures := lowering.checker.GetSignaturesOfType(
			lowering.checker.GetNonNullableType(lowering.checker.GetTypeOfSymbol(member)),
			checker.SignatureKindCall,
		)
		var stops []string
		switch member.Name() {
		case "size":
			continue
		case "clear":
			if len(signatures) != 1 {
				return unjudged
			}
		case "has":
			if len(signatures) != 1 || len(signatures[0].Parameters()) == 0 {
				return unjudged
			}
			stops = append(
				stops,
				lowering.containerWhereOtherGoes(
					lowering.checker.GetTypeOfSymbol(signatures[0].Parameters()[0]),
					key,
					false,
				),
			)
		case "keys":
			if len(signatures) != 1 {
				return unjudged
			}
			yielded := lowering.typeArguments(lowering.checker.GetReturnTypeOfSignature(signatures[0]))
			if len(yielded) == 0 {
				return unjudged
			}
			stops = append(stops, lowering.containerWhereOtherGoes(key, yielded[0], false))
		case "forEach":
			if len(signatures) != 1 || len(signatures[0].Parameters()) == 0 {
				return unjudged
			}
			callbacks := lowering.checker.GetSignaturesOfType(
				lowering.checker.GetTypeOfSymbol(signatures[0].Parameters()[0]),
				checker.SignatureKindCall,
			)
			if len(callbacks) != 1 {
				return unjudged
			}
			taken := []*checker.Type{item, key, collection}
			for index, parameter := range callbacks[0].Parameters() {
				if index >= len(taken) {
					return unjudged
				}
				stops = append(
					stops,
					lowering.containerWhereOtherGoes(taken[index], lowering.checker.GetTypeOfSymbol(parameter), false),
				)
			}
		default:
			return unjudged
		}
		for _, stop := range stops {
			if stop != "" {
				return stop
			}
		}
	}
	return ""
}

// collectionViewForEach is what lowering knew of a forEach through a collection view parameter, for
// the MapForEach its call becomes once a Map or a Set is proven to feed the parameter
// (checkCollectionViews): the parameter's name, the checker's id of the callback's type and what the
// callback returns, as clearOrVisit reads them for a direct forEach, or the stop where either can't be
// said.
type collectionViewForEach struct {
	parameter    string
	callbackType int
	returns      ir.Type
	stop         string
}

// collectionViewForEachSite is where a forEach through a collection view was lowered: its node and the
// function it was lowered into. A generic function's body is lowered once per instance, each its own
// function, so the node alone names a call every instance makes (tsc's clearMap, instantiated per key
// and value type).
type collectionViewForEachSite struct {
	node     *ast.Node
	function int
}

// noteCollectionViewForEach records a forEach call whose receiver is a parameter declared as a
// collection view (callClosure), by its node and the function it's lowered into, so that one lowered
// twice into the same function is recorded once. A non-null
// assertion around the member, `p.forEach!(cb)`, is the same call, its check the Coalesce
// collectionViewCall reads through.
func (lowering *lowering) noteCollectionViewForEach(node *ast.Node) {
	call := node.AsCallExpression()
	callee := ast.SkipOuterExpressions(call.Expression, ast.OEKParentheses|ast.OEKAssertions)
	if call.QuestionDotToken != nil ||
		callee.Kind != ast.KindPropertyAccessExpression ||
		callee.Name().Text() != "forEach" {
		return
	}
	receiver := callee.AsPropertyAccessExpression().Expression
	if !ast.IsIdentifier(receiver) {
		return
	}
	symbol := lowering.symbol(receiver)
	if symbol == nil ||
		len(symbol.Declarations()) != 1 ||
		symbol.Declarations()[0].Kind != ast.KindParameter ||
		!lowering.collectionViewType(lowering.checker.GetTypeAtLocation(symbol.Declarations()[0].Name())) {
		return
	}
	site := collectionViewForEach{parameter: receiver.Text()}
	arguments := call.Arguments.Nodes
	if len(arguments) != 1 {
		site.stop = "forEach through a collection view with other than one callback (#8vcnjma)"
	} else if signatures := lowering.checker.GetSignaturesOfType(
		lowering.checker.GetTypeAtLocation(arguments[0]),
		checker.SignatureKindCall,
	); len(signatures) != 1 {
		site.stop = "forEach through a collection view with an overloaded callback (#8vcnjma)"
	} else {
		site.callbackType = int(lowering.concrete(lowering.checker.GetTypeAtLocation(arguments[0])).Id())
		if result := lowering.checker.GetReturnTypeOfSignature(
			signatures[0],
		); result.Flags()&checker.TypeFlagsVoid == 0 {
			returns, known := lowering.representation(result)
			if !known || slotless(returns) {
				site.stop = "forEach through a collection view with a callback returning " +
					lowering.checker.TypeToString(result) +
					" (#8vcnjma)"
			}
			site.returns = returns
		}
	}
	if lowering.collectionViewForEaches == nil {
		lowering.collectionViewForEaches = map[collectionViewForEachSite]collectionViewForEach{}
	}
	lowering.collectionViewForEaches[collectionViewForEachSite{node: node, function: lowering.functionIndex}] = site
}

// collectionViewCall is a call of has, keys, forEach or clear through parameter, as callClosure lowers
// one: a CallClosure through no direct target, not bound, with no spread and no `?.`, whose callee is
// the member read as a method off the parameter's own read, bare or under the check a required
// structural method's read or a non-null assertion puts around it (ir.MethodCallee). The rewrite drops
// that check with the call, since a Map and a Set have each member. Anything else that reads the
// parameter is no such call.
func collectionViewCall(node any, parameter int) (ir.CallClosure, string, bool) {
	call, isCall := node.(ir.CallClosure)
	if !isCall || call.Direct != 0 || call.Bound || call.Optional || len(call.Spread) != 0 {
		return ir.CallClosure{}, "", false
	}
	property, _, isMethod := ir.MethodCallee(call.Closure)
	if !isMethod || property.Optional {
		return ir.CallClosure{}, "", false
	}
	if read, isRead := property.Object.(ir.Read); !isRead || read.Local != parameter {
		return ir.CallClosure{}, "", false
	}
	switch property.Name {
	case "has", "keys", "forEach", "clear":
		return call, property.Name, true
	}
	return ir.CallClosure{}, "", false
}

// collectionViewSize is a read of size off parameter's own read, as a field, not a method.
func collectionViewSize(node any, parameter int) bool {
	property, isProperty := node.(ir.Property)
	if !isProperty || property.Name != "size" || property.Method || property.Optional || property.Of != ir.Number {
		return false
	}
	read, isRead := property.Object.(ir.Read)
	return isRead && read.Local == parameter
}

// collectionView is one parameter a Map or a Set is handed into as a collection view: the function and
// the parameter's local, the built-ins handed in, and, once proven, what its members become: whether
// the built-ins are Sets, and how they hold their keys and values.
type collectionView struct {
	function, parameter int
	arguments           []generatorArgument
	set                 bool
	key, value          ir.Type
}

// checkCollectionViews proves every parameter a Map or a Set is handed into as a collection view, or
// stops at the first it can't, and rewrites each one's members into the direct nodes (checkIterableViews
// runs it before its own views, whose proof then sees a keys() iterator as the collection's iterator it
// is).
func (lowering *lowering) checkCollectionViews() error {
	views := map[[2]int]*collectionView{}
	var order [][2]int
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
			call, arguments = made, made.Arguments
		}
		for position, argument := range arguments {
			of, isIterable := argument.(ir.IterableOf)
			if !isIterable || !lowering.viewArgument(of) {
				continue
			}
			handed := lowering.generatorArguments[of.Site-1]
			target, isOne := iterableCallTarget(lowering.result, call)
			if !isOne || position >= len(lowering.result.Functions[target].Parameters) {
				failed = lowering.iterableArgumentNotYet(handed, "passed into a parameter of no one body")
				return false
			}
			key := [2]int{target, lowering.result.Functions[target].Parameters[position]}
			if views[key] == nil {
				views[key] = &collectionView{function: target, parameter: key[1]}
				order = append(order, key)
			}
			views[key].arguments = append(views[key].arguments, handed)
		}
		return true
	}
	walk(lowering.result.Main, inspect)
	for _, function := range lowering.result.Functions {
		walk(function.Body, inspect)
	}
	if failed != nil || len(order) == 0 {
		return failed
	}
	var origins []iterableOrigin
	numbered := map[iterableOrigin]int{}
	graph := lowering.iterableViewFlowGraph(lowering.result)
	graph.entry = lowering.iterableOriginEntry(func(origin iterableOrigin) int {
		if number, seen := numbered[origin]; seen {
			return number
		}
		origins = append(origins, origin)
		numbered[origin] = len(origins)
		return len(origins)
	})
	// Every view is proven before any is rewritten, so each proof reads the program as lowered.
	for _, key := range order {
		if proveCollectionViewError := lowering.proveCollectionView(
			views[key],
			graph,
			&origins,
		); proveCollectionViewError != nil {
			return proveCollectionViewError
		}
	}
	for _, key := range order {
		if rewriteCollectionViewError := lowering.rewriteCollectionView(views[key]); rewriteCollectionViewError != nil {
			return rewriteCollectionViewError
		}
	}
	return nil
}

// viewArgument reports whether an IterableOf is a Map or a Set handed into a collection view.
func (lowering *lowering) viewArgument(of ir.IterableOf) bool {
	return of.Of != 0 &&
		of.Site >= 1 &&
		of.Site <= len(lowering.generatorArguments) &&
		lowering.generatorArguments[of.Site-1].view
}

// proveCollectionView holds one collection view to the call rules and its origins to the proof, and
// says what its members become.
// Mutates: view takes what its members become, whether its origins are Sets and the key and value they hold.
func (lowering *lowering) proveCollectionView(
	view *collectionView,
	graph *allocationFlowGraph,
	origins *[]iterableOrigin,
) error {
	argument := view.arguments[0]
	callee := lowering.result.Functions[view.function]
	name := lowering.result.Locals[view.parameter].Name
	switch {
	case callee.Suspends():
		return lowering.iterableArgumentNotYet(argument, "passed into a function that suspends")
	case callee.ReadsArguments || callee.ArgumentsCount != 0:
		return lowering.iterableArgumentNotYet(argument, "passed into a function that reads arguments")
	case lowering.result.Locals[view.parameter].Captured:
		return lowering.iterableArgumentNotYet(argument, "passed into the parameter "+name+", which a closure captures")
	case lowering.result.Locals[view.parameter].Type != ir.Object:
		return lowering.iterableArgumentNotYet(
			argument,
			"passed into the parameter "+name+", a collection view held other than as an object",
		)
	}
	// Every field that names the parameter counts, as generatorParameter counts them, but for the
	// receiver of a member's call, whose arguments are counted as any other expression is, and size.
	methods := map[string]bool{}
	var uses localUseCount
	var count func(node any) bool
	count = func(node any) bool {
		if call, method, isCall := collectionViewCall(node, view.parameter); isCall {
			methods[method] = true
			for _, argument := range call.Arguments {
				walk(argument, count)
			}
			return false
		}
		if collectionViewSize(node, view.parameter) {
			methods["size"] = true
			return false
		}
		uses.node(node, view.parameter)
		return true
	}
	walk(lowering.result.Main, count)
	for _, function := range lowering.result.Functions {
		walk(function.Body, count)
	}
	if uses.reads != 0 || uses.writes != 0 || uses.named != 0 {
		return lowering.iterableArgumentNotYet(argument, "passed into the parameter "+
			name+
			", which its function uses other than by size, has, keys, forEach and clear")
	}
	reaches := graph.ReachingAllocations(ir.Read{Local: view.parameter, Of: ir.Object})
	unproven := slices.Clone(reaches.Reasons)
	// Only forEach hands a value on; has and keys() read keys alone, and size and clear neither.
	sets, maps, first, keys, values := false, false, true, false, false
	for _, number := range reaches.Sites {
		if number < 1 || number > len(*origins) {
			unproven = append(unproven, "an allocation")
			continue
		}
		origin := (*origins)[number-1]
		if origin.builtin != ir.Map || !lowering.generatorArguments[origin.site-1].view {
			unproven = append(unproven, origin.name)
			continue
		}
		key, value := origin.held.key, origin.held.value
		if origin.set {
			sets = true
			key, value = origin.held.element, origin.held.element
		} else {
			maps = true
		}
		if first {
			view.key, view.value, first = key, value, false
			continue
		}
		keys = keys || key != view.key
		values = values || value != view.value
	}
	switch {
	case reaches.Unknown || len(unproven) != 0:
		return lowering.iterableArgumentNotYet(argument, "passed into the parameter "+
			name+
			", a collection view whose other origins its proof can't name ("+
			strings.Join(unproven, "; ")+
			")")
	case first:
		return fmt.Errorf(
			"lower: compiler bug: the collection view %s at %s has no origin",
			name,
			lowering.program.Where(argument.node),
		)
	case sets && maps && (methods["keys"] || methods["forEach"]):
		return lowering.notYet(argument.node, "a Set and a Map both passed into the parameter "+
			name+
			", whose keys() and forEach make what a Set's and a Map's make differently, where the runtime holds both alike (#8vcnjma)")
	case keys || (values && methods["forEach"]):
		return lowering.iterableArgumentNotYet(
			argument,
			"passed into the parameter "+name+", a collection view whose origins hold their keys or values differently",
		)
	}
	view.set = sets
	return nil
}

// rewriteCollectionView makes each member's call through a proven collection view the direct node, in
// the order its function's forEach calls were lowered, and tests the heap kind at the function's
// entry.
func (lowering *lowering) rewriteCollectionView(view *collectionView) error {
	callee := lowering.result.Functions[view.function]
	name := lowering.result.Locals[view.parameter].Name
	var forEaches []collectionViewForEachSite
	for at, site := range lowering.collectionViewForEaches {
		if at.function == view.function && site.parameter == name {
			forEaches = append(forEaches, at)
		}
	}
	slices.SortFunc(
		forEaches,
		func(left, right collectionViewForEachSite) int { return left.node.Pos() - right.node.Pos() },
	)
	// The IR keeps no node to match a call to its record by, only the walk's order, so a function's
	// forEach calls through one view must all take callbacks alike: then no order hands a call another's
	// callback type or result, and any other function stops here, never a guess.
	for _, at := range forEaches[min(1, len(forEaches)):] {
		first, other := lowering.collectionViewForEaches[forEaches[0]], lowering.collectionViewForEaches[at]
		if other.callbackType != first.callbackType || other.returns != first.returns {
			return lowering.notYet(
				at.node,
				"forEach through a collection view called with callbacks of different types (#8vcnjma)",
			)
		}
	}
	read := ir.Read{Local: view.parameter, Of: ir.Object}
	collection := ir.Narrow{Value: ir.Box{Value: read}, To: ir.Map}
	next := 0
	var failed error
	stop := func(what string) {
		if failed == nil {
			failed = lowering.iterableArgumentNotYet(view.arguments[0], "passed into the parameter "+name+", "+what)
		}
	}
	rewrite := func(node ir.Node) ir.Node {
		if failed != nil {
			return node
		}
		if collectionViewSize(node, view.parameter) {
			return ir.MapSize{Map: collection}
		}
		call, method, isCall := collectionViewCall(node, view.parameter)
		if !isCall {
			return node
		}
		switch method {
		case "has":
			if len(call.Arguments) != 1 || call.Arguments[0].Type() != view.key {
				stop("whose has() is asked about a key held otherwise than the collection holds its keys")
				return node
			}
			return ir.MapHas{Map: collection, Key: call.Arguments[0], KeyType: view.key}
		case "keys":
			if len(call.Arguments) != 0 {
				stop("whose keys() is called with arguments")
				return node
			}
			return ir.CollectionIterator{
				Collection: collection,
				Part:       "keys",
				Key:        view.key,
				Value:      view.value,
				Set:        view.set,
			}
		case "clear":
			if len(call.Arguments) != 0 {
				stop("whose clear() is called with arguments")
				return node
			}
			return ir.MapClear{Map: collection}
		}
		if next >= len(forEaches) {
			failed = fmt.Errorf(
				"lower: compiler bug: the collection view %s calls forEach more often than its lowering recorded",
				name,
			)
			return node
		}
		site := lowering.collectionViewForEaches[forEaches[next]]
		next++
		switch {
		case site.stop != "":
			failed = lowering.notYet(forEaches[next-1].node, site.stop)
			return node
		case len(call.Arguments) != 1 || call.Arguments[0].Type() != ir.Closure:
			stop("whose forEach is handed other than one function")
			return node
		}
		return ir.MapForEach{
			Map:          collection,
			Callback:     call.Arguments[0],
			Key:          view.key,
			Value:        view.value,
			Set:          view.set,
			Returns:      site.returns,
			CallbackType: site.callbackType,
		}
	}
	body := rewriteShapeStatements(callee.Body, rewrite)
	if failed != nil {
		return failed
	}
	if next != len(forEaches) {
		return fmt.Errorf(
			"lower: compiler bug: the collection view %s calls forEach %d times where its lowering recorded %d",
			name,
			next,
			len(forEaches),
		)
	}
	message := "compiler bug: the collection view " +
		name +
		" at " +
		lowering.program.Where(view.arguments[0].node) +
		" holds a value that is no Map or Set"
	guard := ir.If{
		Condition: ir.Unary{Operator: ir.Not, Operand: ir.IsMapOrSet{Value: read}},
		Then:      []ir.Statement{ir.Panic{Message: ir.StringConstant{Index: lowering.constant(message)}}},
	}
	lowering.result.Functions[view.function].Body = append([]ir.Statement{guard}, body...)
	return nil
}
