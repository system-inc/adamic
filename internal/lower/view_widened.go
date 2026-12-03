package lower

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
)

// viewSource is a view's target, the type its value had before it (a cast's operand, a checked
// predicate's argument or a tag-proven predicate's parameter, nil when there's none to name), and
// where its value enters the view in the IR: a cast's CheckedCast, the local a structural cast
// admits, or, for a predicate's view, wherever a read is narrowed to the target. Node is the view's
// site, where a graph program's view pair the cycle finder can't relate is named (viewPairGuard).
type viewSource struct {
	source, target *checker.Type
	cast, narrows  bool
	// untagged is a view an untagged union's cast made (untaggedUnionCast), whose cast tests nothing, so
	// viewPairGuard pairs every arm of its source with its target's, related or not.
	untagged bool
	entry    ir.Expression
	node     *ast.Node
}

// viewLie is what one view checks that its source doesn't guarantee. Lied are the names read raw
// through any other type: one the source lacks, one the source holds as a checked view itself
// (both lied at the top), and every name inside a field the source doesn't hold as the view does
// (lied inside). Held are the names the source has, each with the source's type for it, honest
// through a type whose field it fits. Honest are the names inside a field the source holds as the
// view does.
type viewLie struct {
	liedTop, liedInside, honest map[string]bool
	held                        map[string]*checker.Type
}

// The sites a viewed value's flow reaches where it enters a view, which no allocation has (those
// are negative): the view's own value, and a value a checked read took out of a viewed one.
const (
	viewedValueSite = 1
	viewedFieldSite = 2
)

// viewWidenedReadRuns, when a test sets it, counts checkViewWidenedReads' runs, so a test can hold a
// first-link lowering to one run however many findings it traps. It's nil outside that test.
var viewWidenedReadRuns atomic.Pointer[atomic.Int64]

// viewLieCompared, set only by tests, is shown every view's lie as checkViewWidenedReads weighs it,
// with the names it was taken from, so a test can hold both to the walk they replaced. Tests that
// set it aren't parallel, and no parallel test runs beside a sequential one.
var viewLieCompared atomic.Pointer[func(*lowering, *viewContractNames, viewSource, viewLie)]

// A checked view's fields are checked where they're read, under the view's receiver type
// (CheckedFieldKey). The value the view admitted can be seen as another type after: widened by an
// assignment, an argument, a return, a field or element store, a capture or a conditional's arm.
// A read through that type was a plain read, so it read a lying layout's field as the type it
// claims, and native crashed where Node printed the field. So a read of a field a view checks,
// through a receiver type that doesn't check it, is checked where it's made (Program.WidenedReads,
// #zpzm9ta head 1) when the receiver may hold a viewed value, and when the reach is unknown. It's
// checked by name against the read's own declared type, which is all the program assumes of its
// result, and a lie stops there with the checked read's located message. A read whose name a
// getter has stays NotYet, since a checked read can't run one.
//
// Whether it may is asked of the shared allocation graph with an entry hook: the receiver's flow
// reaches where a value enters a view, and stops there. Asking which allocations it reaches would
// refuse every read made before the view (the tag test, the producer's own type), since those
// reach the same allocation, and a layout lies only once a view claims it. The entries, one for
// each place view registers one:
//
//   - a cast's CheckedCast (interfaceCast, and cast's tag cast), the value itself;
//   - a structural cast (structuralViewCast), which leaves no IR node of its own: every read of
//     the local it casts, a superset of where the admitted value goes;
//   - a predicate's view, a checked call's (predicateMembership) or a tag-proven predicate's
//     (predicateRefusal), no node either: every read of each local the checker narrowed some
//     read of to the target (narrowedEntries), which is where a true result admits the value;
//   - a checked read of an aggregate field, the value inside a viewed value.
//
// A view whose entry names no local (a predicate that narrows a field read, a structural cast of
// something other than a local) falls back to the allocations it may reach, as checkViewCopies
// does. Predicate views give no ViewOrigin, only nil, so that reach is unknown and every read the
// fallback weighs is checked. The flow follows what the graph follows: locals (a captured one is
// the same local, in its cell), parameters, returns, conditional arms, and literal fields and
// elements at a constant index. Anything else, a Map value, a for-of element or one at a computed
// index, a callback's parameter, is Unknown, and a read on Unknown reach is checked.
//
// A field the view's source already held is honest through a type it fits, as the cast changed
// nothing the source guaranteed. Views register as their casts lower, so this is decided once
// lowering is done.
//
// Which reads it weighs is viewReadOf's (view_reads.go): a field read of the NotYet class, and a
// whole-value reader (encodeJson), which reads every field of its value and of what that holds raw,
// so it's NotYet when anything in it may come from a view's entry, vouched for or not.
//
// Any lowering but a first-link one stops at the first finding. A first-link one gathers every finding
// of the run and goes on past each (firstLinkFindings), so firstLinkPass traps them together and the run's
// views, entries, flow graphs and allocation sites are made once, not once for each trap: on tsc the
// pass ran about 130 times, some 13 s each, until the door's bound (#vkfjcc1). A finding's read is
// never marked, so a later round meets it again, and it's taken once.
func (lowering *lowering) checkViewWidenedReads() error {
	if counter := viewWidenedReadRuns.Load(); counter != nil {
		counter.Add(1)
	}
	names := map[string]bool{}
	for key := range lowering.result.CheckedFields {
		// A record's field is checked under its bare name, and is no view's.
		receiver, name, keyed := strings.Cut(key, ":")
		if _, parseError := strconv.Atoi(receiver); !keyed || parseError != nil {
			continue
		}
		names[name] = true
	}
	if len(names) == 0 {
		return nil
	}
	lies := make([]viewLie, len(lowering.viewSources))
	entryLocals := map[int]bool{}
	var unentered []viewLie
	contractNames := newViewContractNames(lowering.result.ViewContracts)
	for index, view := range lowering.viewSources {
		lies[index] = lowering.viewLie(view, contractNames)
		if compare := viewLieCompared.Load(); compare != nil {
			(*compare)(lowering, contractNames, view, lies[index])
		}
		read, isRead := view.entry.(ir.Read)
		switch {
		case view.cast:
		case view.narrows:
			if !lowering.narrowedEntries(view.target, entryLocals) {
				unentered = append(unentered, lies[index])
			}
		case isRead:
			entryLocals[read.Local] = true
		default:
			unentered = append(unentered, lies[index])
		}
	}
	assignAllocationSites(lowering.result)
	entry := func(value ir.Expression) int {
		switch value := value.(type) {
		case ir.CheckedCast:
			if value.CheckedFields {
				return viewedValueSite
			}
		case ir.Read:
			if entryLocals[value.Local] {
				return viewedValueSite
			}
		case ir.Call:
			// An overload result check's call admits its value into whatever view its membership reads
			// through, and the caller's local holds the result as the call's declared type, never a
			// narrowing, so narrowedEntries finds no read of it. Every such call is an entry, not only
			// one whose check registered a view: a second call site of the same overload finds its view
			// cached and registers none (Language's q06 and v10 on #z5d0jye). A call whose result no view
			// checks adds nothing, since only names some view checks are weighed.
			if lowering.overloadCheckCalls[value.Function] {
				return viewedValueSite
			}
		case ir.Property:
			// A widened read this pass checked takes a value out of one that may be viewed, as a view member's
			// checked read does, so what it reads is weighed as inside a viewed value.
			if (lowering.result.CheckedFields[ir.CheckedFieldKey(value.ViewReceiverTypeID, value.Name)] ||
				lowering.result.WidenedReads[ir.WidenedReadKey(value)]) && viewAggregate(value) {
				return viewedFieldSite
			}
		}
		return 0
	}
	var entered *allocationFlowGraph
	var graph *allocationFlowGraph
	var viewed map[int]bool
	unknown := len(lowering.result.ViewOrigins) == 0
	var refused error
	var gathered firstLinkFindings
	// stops takes a finding, and says whether the pass stops at it: any lowering but a first-link one does,
	// and a first-link one gathers it and goes on.
	stops := func(stop error) bool {
		if !lowering.firstLinkTraps {
			return true
		}
		gathered.add(stop)
		return false
	}
	// gather is stops for a finding inspect met: it's refused, and the walk ends, where the pass stops.
	gather := func(stop error) bool {
		if stops(stop) {
			refused = stop
			return false
		}
		return true
	}
	inspect := func(node any) bool {
		if refused != nil {
			return false
		}
		read, isProperty := node.(ir.Property)
		// A read with no place in the source is lowering's own, a predicate's tag test, and no read
		// through a type. A method read counts: a callable field is read raw too.
		if !isProperty ||
			read.ViewWhere == "" ||
			!names[read.Name] ||
			viewReadOf(lowering.result, read) != viewReadNotYet {
			return true
		}
		field := lowering.viewTypes[read.ViewTypeID]
		reaches := entered.ReachingAllocations(read.Object)
		inside := reaches.Unknown || slices.Contains(reaches.Sites, viewedFieldSite)
		demanded := inside && !viewVouched(lies, read.Name, field, true, lowering.checker) ||
			slices.Contains(reaches.Sites, viewedValueSite) &&
				!viewVouched(lies, read.Name, field, false, lowering.checker)
		if !demanded && len(unentered) != 0 && !viewVouched(unentered, read.Name, field, true, lowering.checker) {
			if graph == nil {
				var reachUnknown bool
				graph, viewed, reachUnknown = lowering.viewedAllocations(lowering.result, false)
				unknown = unknown || reachUnknown
			}
			allocations := graph.ReachingAllocations(read.Object)
			demanded = unknown || allocations.Unknown
			for _, site := range allocations.Sites {
				demanded = demanded || viewed[site]
			}
		}
		if !demanded {
			return true
		}
		if read.Method {
			// A method read keeps its view only where readiness certifies the callable
			// (certifiedUntaggedCallableRead), and is a plain read otherwise, so marking it would let it through
			// unchecked. It stays NotYet until the adapter's road for it is traced.
			return gather(&NotYet{Where: read.ViewWhere, What: "a read of method " +
				read.Name +
				" through " +
				lowering.widenedThrough(read) +
				", which may hold a checked view's value"})
		}
		if lowering.accessorNames[read.Name] {
			// A checked read looks only at data slots, so where a getter answers the name it reads "found missing" and
			// stops a program Node runs. That divergence is caught here, at compile time, until the checked read can
			// call a getter (Compiler on #zpzm9ta).
			return gather(&NotYet{Where: read.ViewWhere, What: "a read of field " +
				read.Name +
				" through " +
				lowering.widenedThrough(read) +
				", which may hold a checked view's value, where a getter named " +
				read.Name +
				" may answer it"})
		}
		// The read is checked where it's made, by name, against its own declared type: the contract viewedField gave
		// it, which readiness keeps once CheckedRead says so. That's enough because the read's result is used at that
		// type, so a stored value that passes the check by name and representation is exactly what the rest of the
		// program assumes, and a lie deeper down stops at the read that meets it, which is weighed here the same way.
		// The mark must be made before readiness strips an unchecked read's view (lower.go runs this pass before
		// readiness), or it changes nothing. A key two reads share, two lowerings of one source read or two reads
		// with no place, checks both, which only adds checks. A generator frame, which has no shape, never reaches a
		// named-field read: checkGeneratorRoads keeps it to its iteration.
		if lowering.result.WidenedReads == nil {
			lowering.result.WidenedReads = ir.SortedMap[string, bool]{}
		}
		lowering.result.WidenedReads[ir.WidenedReadKey(read)] = true
		return true
	}
	// Each mark can make a read of what it reads demanded, and the graph keeps what it reached (its projection
	// frames), so each round asks a fresh one, until a round marks nothing new. A marked read is checked, so a later
	// round passes over it, and the rounds end.
	for {
		entered = lowering.flowGraph(lowering.result)
		entered.entry = entry
		marked := len(lowering.result.WidenedReads)
		walk(lowering.result.Main, inspect)
		for _, function := range lowering.result.Functions {
			walk(function.Body, inspect)
		}
		// A read finishAccessors made a dispatcher's call isn't a Property in the program any more, and its
		// dispatcher's fallback reads the slot unchecked, so it's weighed here as it was lowered, its receiver as
		// lowering made it (#3jj9dzg). Its own receiver is all that's walked: a read inside that receiver is in
		// the program as itself, or a dispatched read of its own. A getter answers its name, so where it's demanded
		// it stops NotYet by the getter rule above and is never marked.
		for _, read := range lowering.dispatchedReads {
			if lowering.firstLinkSkipsAt(read.ViewWhere) {
				continue
			}
			inspect(read)
		}
		if refused != nil {
			return refused
		}
		if len(lowering.result.WidenedReads) == marked {
			break
		}
	}
	if len(lowering.result.WidenedReads) != 0 {
		// checkLazyViewReads judged every checked read when findCycles ran it, before these were marked, so the marked
		// reads are judged now by the same rules: what emission can't express, or an unsupported contract family,
		// stops here with its own message, never at an emitter's compiler-bug panic.
		if judgeCheckedViewReadsError := lowering.judgeCheckedViewReads(
			func(read ir.Property) bool { return lowering.result.WidenedReads[ir.WidenedReadKey(read)] },
		); judgeCheckedViewReadsError != nil {
			if stops(judgeCheckedViewReadsError) {
				return judgeCheckedViewReadsError
			}
			// The judgment stops at its first, so what it would meet past that is judged by a run again.
			gathered.rerun = true
		}
	}
	// A whole-value reader reads every field of the value and of what it holds, through no view and
	// no type the source vouched for, so nothing a view claimed may be anywhere in it.
	for _, whole := range lowering.wholeObjectCopies {
		if lowering.firstLinkSkips(whole.node) {
			continue
		}
		if whole.reader == "" {
			continue
		}
		demanded := deepReach(
			entered,
			whole.source,
			func(site int) bool { return site == viewedValueSite || site == viewedFieldSite },
		)
		if !demanded && len(unentered) != 0 {
			if graph == nil {
				var reachUnknown bool
				graph, viewed, reachUnknown = lowering.viewedAllocations(lowering.result, false)
				unknown = unknown || reachUnknown
			}
			demanded = unknown || deepReach(graph, whole.source, func(site int) bool { return viewed[site] })
		}
		if !demanded {
			continue
		}
		var stop error
		if whole.reader == "bind lookup" {
			stop = lowering.notYet(whole.node, "bind through a receiver that may hold a checked view")
		} else {
			stop = lowering.notYet(whole.node, "a read of every field of a value of type "+
				lowering.checker.TypeToString(whole.copied)+
				" by "+
				whole.reader+
				", which may hold a checked view's value")
		}
		if stops(stop) {
			return stop
		}
	}
	return gathered.err()
}

// widenedThrough names the type a widened read is made through, for its message.
func (lowering *lowering) widenedThrough(read ir.Property) string {
	if receiver := lowering.viewTypes[read.ViewReceiverTypeID]; receiver != nil {
		return "type " + lowering.checker.TypeToString(receiver)
	}
	return "an unnamed type"
}

// deepReach says whether a value, or anything its fields, elements and stores hold, may reach a
// site hit names, or an unknown one.
func deepReach(graph *allocationFlowGraph, value ir.Expression, hit func(int) bool) bool {
	index := graph.projectionIndex()
	seen := map[int]bool{}
	queue := []ir.Expression{value}
	for len(queue) != 0 {
		value := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		reaches := graph.ReachingAllocations(value)
		if reaches.Unknown {
			return true
		}
		for _, site := range reaches.Sites {
			if hit(site) {
				return true
			}
			if seen[site] {
				continue
			}
			seen[site] = true
			if literal, ok := index.records[site]; ok {
				for _, field := range literal.Fields {
					if viewAggregate(field.Value) {
						queue = append(queue, field.Value)
					}
				}
				if literal.Spread != nil {
					queue = append(queue, literal.Spread)
				}
			}
			if literal, ok := index.arrays[site]; ok {
				for _, element := range literal.Elements {
					if viewAggregate(element) {
						queue = append(queue, element)
					}
				}
			}
			for _, values := range index.stores[site] {
				for _, stored := range values {
					if viewAggregate(stored) {
						queue = append(queue, stored)
					}
				}
			}
		}
	}
	return false
}

// narrowedEntries adds to locals each local a read of was narrowed to a type holding target, the
// value a predicate's true result admits at its caller. It says false when a field read was
// narrowed to one too, a value with no local to name.
//
// Mutates: locals is the caller's set of the locals a read narrowed, which this adds each one found to.
func (lowering *lowering) narrowedEntries(target *checker.Type, locals map[int]bool) bool {
	for _, narrowed := range lowering.narrowedFields {
		if lowering.typeHolds(narrowed, target) {
			return false
		}
	}
	for local, types := range lowering.narrowedReads {
		for _, narrowed := range types {
			locals[local] = locals[local] || lowering.typeHolds(narrowed, target)
		}
	}
	return true
}

// typeHolds says whether a type is target, or a union or intersection holding it. A member is
// taken as it is: GetNonNullableType of a type parameter is an intersection holding it again.
func (lowering *lowering) typeHolds(held, target *checker.Type) bool {
	nonNullable := lowering.checker.GetNonNullableType(lowering.concrete(held))
	return nonNullable.Id() == target.Id() || lowering.membersHold(nonNullable, target, map[*checker.Type]bool{})
}

// membersHold says whether held is target, or a union or intersection whose members, at any depth, hold it.
//
// Mutates: seen is the walk's set of types already asked, shared with every call it makes so a recursive type is
// asked once.
func (lowering *lowering) membersHold(held, target *checker.Type, seen map[*checker.Type]bool) bool {
	if held.Id() == target.Id() {
		return true
	}
	if seen[held] || held.Flags()&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) == 0 {
		return false
	}
	seen[held] = true
	for _, member := range held.Types() {
		if lowering.membersHold(member, target, seen) {
			return true
		}
	}
	return false
}

// narrowedRead keeps the type the checker narrowed a read of a local to, when it isn't the
// local's own (narrowedEntries).
func (lowering *lowering) narrowedRead(node *ast.Node, local int) {
	symbol := lowering.symbol(node)
	if symbol == nil {
		return
	}
	narrowed := lowering.checker.GetTypeAtLocation(node)
	if narrowed.Id() == lowering.checker.GetTypeOfSymbol(symbol).Id() {
		return
	}
	if lowering.narrowedReads == nil {
		lowering.narrowedReads = map[int]map[int]*checker.Type{}
	}
	if lowering.narrowedReads[local] == nil {
		lowering.narrowedReads[local] = map[int]*checker.Type{}
	}
	lowering.narrowedReads[local][int(narrowed.Id())] = narrowed
}

// viewLie is what a view checks that its source doesn't guarantee: its target's own fields, and
// the fields of the contracts inside them, taken from contractNames once for each component the
// fields' contracts fall in.
func (lowering *lowering) viewLie(view viewSource, contractNames *viewContractNames) viewLie {
	lie := viewLie{
		liedTop:    map[string]bool{},
		liedInside: map[string]bool{},
		honest:     map[string]bool{},
		held:       map[string]*checker.Type{},
	}
	var source *checker.Type
	if view.source != nil {
		source = lowering.checker.GetNonNullableType(lowering.concrete(view.source))
	}
	contracts := map[string]ir.ViewContractID{}
	if id := lowering.result.ViewContractTypes[int(view.target.Id())]; id != 0 {
		for _, field := range lowering.result.ViewContracts[id-1].Fields {
			contracts[field.Name] = field.Contract
		}
	}
	// The components whose names are lied inside, and those honest, each taken once however many
	// fields fall in it.
	liedInside, honest := map[int]bool{}, map[int]bool{}
	for _, property := range lowering.checker.GetPropertiesOfType(view.target) {
		var held *ast.Symbol
		if source != nil &&
			!lowering.result.CheckedField(lowering.viewFieldReceiverTypeID(nil, source), property.Name) {
			held = lowering.checker.GetPropertyOfType(source, property.Name)
		}
		if held == nil {
			lie.liedTop[property.Name] = true
		} else {
			lie.held[property.Name] = lowering.checker.GetTypeOfSymbol(held)
		}
		if held == nil ||
			!lowering.checker.IsTypeAssignableTo(
				lowering.checker.GetTypeOfSymbol(held),
				lowering.checker.GetTypeOfSymbol(property),
			) {
			contractNames.take(contracts[property.Name], liedInside)
		} else {
			contractNames.take(contracts[property.Name], honest)
		}
	}
	contractNames.add(liedInside, lie.liedInside)
	contractNames.add(honest, lie.honest)
	return lie
}

// viewContractNames is every field name each contract of a program checks, through its fields and
// members, so a view's lie takes a field's names in one look, not a walk (viewLie). What a contract
// reaches is a function of its id alone while checkViewWidenedReads weighs the views, as nothing
// adds a contract then, and on tsc the graph through Node's fields reaches most contracts, which a
// walk for every property of every view crossed again each time (#3znvza1). So the names are kept
// once for each strongly connected component of the graph the fields' contracts and the members
// make: every contract in one reaches every other, so they share their names, every field name of
// each and every name of each component they reach.
type viewContractNames struct {
	// component is each contract's component, by its id less one.
	component []int
	// names is each component's names, by its number.
	names [][]string
}

// viewContractNameSteps, when a test sets it, counts the steps the names take: each contract and
// edge the components cross, and each name a component or a lie takes in. It's nil outside that
// test.
var viewContractNameSteps atomic.Pointer[atomic.Int64]

// newViewContractNames finds the contracts' components with Tarjan's algorithm, on a stack of its
// own, since tsc's contract graph is deep. A component comes out after every component it reaches,
// so its successors' names are done when its own are taken. An edge is a field's contract or a
// member, and an id of 0 or past the contracts is no edge, as the walk took it.
func newViewContractNames(contracts []ir.ViewContract) *viewContractNames {
	var steps int64
	edges := make([][]int, len(contracts))
	for node, contract := range contracts {
		for _, field := range contract.Fields {
			edges[node] = viewContractEdge(edges[node], field.Contract, len(contracts))
		}
		for _, member := range contract.Members {
			edges[node] = viewContractEdge(edges[node], member, len(contracts))
		}
	}
	contractNames := &viewContractNames{component: make([]int, len(contracts))}
	for node := range contractNames.component {
		contractNames.component[node] = -1
	}
	// order is each contract's place in the search, from 1, or 0 before it's reached; low is the
	// earliest place it reaches through contracts still on the stack.
	order := make([]int, len(contracts))
	low := make([]int, len(contracts))
	onStack := make([]bool, len(contracts))
	// merged is, for each component, the component plus one whose names last took its own, so a
	// component's names are taken in once however many edges lead to it.
	merged := make([]int, len(contracts))
	var stack []int
	type frame struct{ node, edge int }
	var frames []frame
	reached := 0
	visit := func(node int) {
		reached++
		order[node], low[node] = reached, reached
		stack = append(stack, node)
		onStack[node] = true
		frames = append(frames, frame{node: node})
	}
	for root := range contracts {
		if order[root] != 0 {
			continue
		}
		visit(root)
		for len(frames) != 0 {
			top := &frames[len(frames)-1]
			node := top.node
			if top.edge < len(edges[node]) {
				next := edges[node][top.edge]
				top.edge++
				steps++
				if order[next] == 0 {
					visit(next)
				} else if onStack[next] {
					low[node] = min(low[node], order[next])
				}
				continue
			}
			frames = frames[:len(frames)-1]
			steps++
			if len(frames) != 0 {
				parent := frames[len(frames)-1].node
				low[parent] = min(low[parent], low[node])
			}
			if low[node] != order[node] {
				continue
			}
			// node roots a component: it and every contract above it on the stack.
			component := len(contractNames.names)
			first := len(stack) - 1
			for stack[first] != node {
				first--
			}
			members := stack[first:]
			for _, member := range members {
				onStack[member] = false
				contractNames.component[member] = component
			}
			names := map[string]bool{}
			for _, member := range members {
				for _, field := range contracts[member].Fields {
					names[field.Name] = true
				}
				steps += int64(len(contracts[member].Fields))
				for _, next := range edges[member] {
					if successor := contractNames.component[next]; successor != component &&
						merged[successor] != component+1 {
						merged[successor] = component + 1
						for _, name := range contractNames.names[successor] {
							names[name] = true
						}
						steps += int64(len(contractNames.names[successor]))
					}
				}
			}
			stack = stack[:first]
			contractNames.names = append(contractNames.names, slices.Collect(maps.Keys(names)))
		}
	}
	countViewContractNameSteps(steps)
	return contractNames
}

// viewContractEdge is edges with the contract id names, by its index, unless id names none.
func viewContractEdge(edges []int, id ir.ViewContractID, count int) []int {
	if id == 0 || int(id) > count {
		return edges
	}
	return append(edges, int(id)-1)
}

// take adds the component of contract id to components, unless id names none: 0, or past the
// contracts, which add no name.
//
// Mutates: components is the caller's set of components, which this adds the contract's to.
func (contractNames *viewContractNames) take(id ir.ViewContractID, components map[int]bool) {
	if id == 0 || int(id) > len(contractNames.component) {
		return
	}
	components[contractNames.component[id-1]] = true
}

// add adds every name of each of components to names.
//
// Mutates: names is the caller's set of names, which this adds each component's to.
func (contractNames *viewContractNames) add(components map[int]bool, names map[string]bool) {
	steps := int64(len(components))
	for component := range components {
		for _, name := range contractNames.names[component] {
			names[name] = true
		}
		steps += int64(len(contractNames.names[component]))
	}
	countViewContractNameSteps(steps)
}

// countViewContractNameSteps adds steps to viewContractNameSteps' count, when a test keeps one.
func countViewContractNameSteps(steps int64) {
	if counter := viewContractNameSteps.Load(); counter != nil {
		counter.Add(steps)
	}
}

// viewVouched says whether every view that checks name had it from its source, as a type that
// fits read, the field's type where it's read: then the read sees what the source already
// guaranteed. Inside is whether the value may be one inside a viewed value, where a name the view
// lies about in a field counts too and a name inside an honest field is vouched for. A read whose
// field type lowering didn't record is never vouched for, and nor is a name no view accounts for.
func viewVouched(lies []viewLie, name string, read *checker.Type, inside bool, typeChecker *checker.Checker) bool {
	vouched := false
	for _, lie := range lies {
		if lie.liedTop[name] || inside && lie.liedInside[name] {
			return false
		}
		if held, ok := lie.held[name]; ok {
			if read == nil || !typeChecker.IsTypeAssignableTo(held, read) {
				return false
			}
			vouched = true
		}
		vouched = vouched || inside && lie.honest[name]
	}
	return vouched
}
