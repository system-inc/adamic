package lower

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// allocationFlowGraph is the shared may-flow graph used by graph regions and
// shape certification. It never changes ownership when queried.
type allocationFlowGraph struct {
	projection      *allocationProjection
	projectionReads map[int]ir.AllocationSet
	projectionBusy  map[int]bool
	// projectionFrames memoizes a projected query that isn't a bare Read, keyed by the expression, its
	// depth and the Reads and receivers busy around it (allocation_flow_graph_shape.go's projectionFrame).
	projectionFrames map[string]ir.AllocationSet
	// projectionOpen is each value other than a bare Read whose projected query is open on the stack,
	// spelled whole by projectionFrame: met again, at any depth, it answers Unknown, as a busy Read does
	// (#r1ef873).
	projectionOpen    map[string]bool
	program           *ir.Program
	sources           map[int][]ir.Expression
	unknownParameters map[int]bool
	// unknownWrites are the locals a node writes with a value the walk can't name, by local plus one,
	// each with why (flowLocalWrites): a for-of's binding takes each element, and a catch's what was
	// thrown. A local that is also assigned keeps this, so a query reaching it is Unknown rather than
	// only what the assignments write.
	unknownWrites map[int]string
	// entry, when set, names a value an expression is where it enters a view: the flow stops there
	// and reaches the site entry gives, which no allocation has (lowering_view_widened.go).
	entry func(ir.Expression) int
	// running is whether each function could run when the graph was built (runningFunctions): one
	// that couldn't had its writes, returns and calls left out, so checkFlowLiveness holds it to
	// that at the end of lowering.
	running []bool
	// recordWrites are the values recordValuesNode's sources hold, each with the write that stored
	// it, in the order collect met them, so recordValuesUnknown can name the first it can't place.
	recordWrites []recordWrite
}

// unknownAt is why a node's value may come from somewhere the graph doesn't name, if it may: a
// parameter some call the graph can't see may pass anything, and a local a node writes with a value
// the walk can't name (flowLocalWrites) holds that too. Every reader of the graph's sources asks this
// before it trusts them, rather than reading either map.
func (graph *allocationFlowGraph) unknownAt(node int) (string, bool) {
	if graph.unknownParameters[node] {
		return "parameter may receive untracked or omitted arguments", true
	}
	if why, written := graph.unknownWrites[node]; written {
		return why, true
	}
	return "", false
}

func (graph *allocationFlowGraph) resultNode(function int) int {
	return len(graph.program.Locals) + function + 1
}

// recordValuesNode is every value any record of the program holds, one node past the functions'
// results: a read of a record's entry (a RecordCall get, a RecordCoalesce) is a value of it. It's one
// node for every record, never one per record type, since tsc sees CompilerOptions as OptionsBase and
// as MapLike and back, and a write through one type is read through another (Runtime's ruling on
// #y852c3c: judge by allocation, never by declared type). Its sources are every value collect sees
// stored into a record (noteRecordWrite); one the graph can't place makes every read of it Unknown,
// through unknown() as any source does, and never sets a program-wide flag itself.
//
// What it doesn't do yet on tsc (Correctness's census of #y852c3c, typescript/y852c3c-census 5366bd06):
// in each of the 20 unit snapshots that hold a checked slot read, this node is Unknown for having no
// writer at all ("no tracked producer"), never for a write, so those units' array demand is total, as
// it was before the node existed. Whether production's whole-program graph has the writers is #8r6ahkv.
func (graph *allocationFlowGraph) recordValuesNode() int {
	return len(graph.program.Locals) + len(graph.program.Functions) + 1
}

// noteRecordWrite adds value, stored into a record by what by names in function (-1 for the program's
// own body), to recordValuesNode's sources. A known scalar holds no allocation (viewArrayAggregate),
// so it's no source: a record of numbers and strings beside its arrays doesn't make the node Unknown.
// It's the node's only way in: a value entering a record otherwise is stopped today (an index-signature
// spread, Object.fromEntries spread in, Object.assign on a record; TestRecordValuesEnterOnlyThroughNotedWrites).
func (graph *allocationFlowGraph) noteRecordWrite(value ir.Expression, by string, function int) {
	if !viewArrayAggregate(value) {
		return
	}
	where := "the program's body"
	if function >= 0 {
		where = "function " + graph.program.Functions[function].Name
	}
	values := graph.recordValuesNode()
	graph.sources[values] = append(graph.sources[values], value)
	graph.recordWrites = append(graph.recordWrites, recordWrite{value: value, by: by + " in " + where})
}

// recordValuesUnknown is whether recordValuesNode can hold a value the graph can't place, and why: the
// first write, in the order collect met them, whose value reaches no known allocation, named by the IR
// that stored it, where, and its value's reasons. A node no write feeds reaches no allocation, which is
// Unknown too, as ReachingAllocations says of any value with no producer.
func (graph *allocationFlowGraph) recordValuesUnknown() (bool, string) {
	reaches := graph.ReachingAllocations(ir.RecordCall{Method: "get"})
	if !reaches.Unknown {
		return false, ""
	}
	for _, write := range graph.recordWrites {
		if stored := graph.ReachingAllocations(write.value); stored.Unknown {
			return true, write.by + ": " + strings.Join(stored.Reasons, "; ")
		}
	}
	return true, strings.Join(reaches.Reasons, "; ")
}

// noteWrites records each local the fields of value write by a row of flowLocalWrites with a reason,
// looking into the plain structs it holds (a ForOf's Bindings) and leaving the statements and
// expressions it holds to walk. A ForOf with a pattern leaves Local unused, and a Try's CatchLocal is
// -1 when the catch binds nothing, as localUseCount reads them.
func (graph *allocationFlowGraph) noteWrites(value reflect.Value) {
	if value.Kind() != reflect.Struct {
		return
	}
	fields := writeFieldsFor(value.Type())
	if len(fields.writes) == 0 && len(fields.inner) == 0 {
		return
	}
	pattern := value.Type() == reflect.TypeOf(ir.ForOf{}) && value.FieldByName("Pattern").Len() != 0
	for _, write := range fields.writes {
		local := int(value.Field(write.index).Int())
		if write.name == "ForOf.Local" && pattern || local < 0 {
			continue
		}
		graph.unknownWrites[local+1] = write.why
	}
	for _, index := range fields.inner {
		field := value.Field(index)
		if field.Kind() == reflect.Struct {
			graph.noteWrites(field)
			continue
		}
		for element := 0; element < field.Len(); element++ {
			graph.noteWrites(field.Index(element))
		}
	}
}

func (graph *allocationFlowGraph) follow(
	expression ir.Expression,
	allocation func(int),
	demand func(int),
	unknown func(string),
) {
	program := graph.program
	follow := func(value ir.Expression) { graph.follow(value, allocation, demand, unknown) }
	if expression == nil {
		unknown("missing expression")
		return
	}
	// A record entry's read is a value some record holds. It's asked before GraphTypes, which a
	// RecordCall carries for the arrays values and entries make, allocations views don't track.
	switch read := expression.(type) {
	case ir.RecordCall:
		if read.Method == "get" {
			demand(graph.recordValuesNode())
			return
		}
	case ir.RecordCoalesce:
		// r[k] ??= value is the entry r holds, or value, stored there and so one of the node's sources.
		demand(graph.recordValuesNode())
		return
	default:
		// Every other expression is no record entry read, so the tests below take it.
	}
	value := reflect.ValueOf(expression)
	if field := value.FieldByName("GraphTypes"); field.IsValid() {
		// Ownership metadata also labels collection operations. Views only
		// prove the literal layouts indexed by their projection analysis.
		switch expression.(type) {
		case ir.ObjectLiteral, ir.ArrayLiteral:
		default:
			unknown(fmt.Sprintf("untracked allocation source %T", expression))
			return
		}
		ids, isIds := field.Interface().([]int)
		if !isIds {
			// Invariant: ir.ObjectLiteral and ir.ArrayLiteral, the only types that reach here, carry GraphTypes as
			// a []int.
			panic(fmt.Sprintf("%T's GraphTypes is a %s", expression, field.Type()))
		}
		if len(ids) == 0 || ids[len(ids)-1] >= 0 {
			unknown("allocation has no site identity")
		} else {
			allocation(ids[len(ids)-1])
		}
		return
	}
	switch followed := expression.(type) {
	case ir.Read:
		demand(followed.Local + 1)
	case ir.Call:
		if len(program.CallTargets(followed)) == 0 {
			unknown("call has no tracked target")
		}
		for _, target := range program.CallTargets(followed) {
			demand(graph.resultNode(target))
		}
	case ir.CallClosure:
		targets := program.ClosureTargets(followed)
		if targets.Unknown {
			unknown("opaque closure")
			return
		}
		for _, target := range targets.Functions {
			demand(graph.resultNode(target))
		}
	case ir.Conditional:
		follow(followed.WhenTrue)
		follow(followed.WhenNot)
	case ir.Box:
		follow(followed.Value)
	case ir.Narrow:
		follow(followed.Value)
	case ir.Unwrap:
		follow(followed.Value)
	case ir.Defined:
		// Road 6: a read the checker narrowed undefined (or null) out of is checked, and hands on Value
		// or stops, as graph_flow_classes.go's wrapper reads it.
		follow(followed.Value)
	case ir.CheckedCast:
		follow(followed.Value)
	case ir.Undefined, ir.Null:
		// Neither is an allocation, so neither adds a site. A value that's only ever one of them
		// reaches no site, which ReachingAllocations reports as Unknown, never as a proof.
	case ir.NumberConstant, ir.StringConstant, ir.BooleanConstant:
		// A number, string or boolean constant, boxed or not (Box forwards here), is never an array, a
		// record or an object: a StringConstant is a heap string natively, and no more. So it can never
		// be the allocation a view's demand is about, and it adds no site, as undefined and null don't.
		// Demand is judged at the aggregate's own site, and a viewed array's elements are checked per
		// handout whatever they are, so a constant reaching no site drops no check that was ever needed
		// (Runtime's ruling on #y852c3c). A value that's only ever constants reaches no site, which
		// ReachingAllocations still reports as Unknown. A regular expression literal (ir.RegExpNew) is an
		// object, not one of these, and stays an untracked source.
	case ir.Coalesce:
		// Value ?? Fallback is Value when it's present and Fallback otherwise: a default's
		// declaration over its incoming argument (lowering_functions.go's lowerBody) is one. A non-null
		// assertion lowers to Value ?? panic (lowering_non_null.go), which hands on Value itself or stops,
		// so its Fallback is no value and isn't followed.
		follow(followed.Value)
		if followed.Panic == nil {
			follow(followed.Fallback)
		}
	case ir.Logical:
		// x || y and x && y each give back one operand or the other (ir/taste.go), so the value reaches what
		// either does. Where lowering converts the left operand to the result's type, an object is held as
		// itself; the fresh values that conversion makes are scalars and falsy lefts, which reach no site.
		follow(followed.Left)
		follow(followed.Right)
	default:
		unknown(fmt.Sprintf("untracked source %T", expression))
	}
}

// viewedFrom is viewedAllocations from the given origins only, on a graph whose program already
// numbers its allocation sites: what one view reaches, where viewedAllocations is what every view
// does (lowering_class_accessors.go judges a getter against one view's origin by it).
func (graph *allocationFlowGraph) viewedFrom(origins []ir.Expression, throughSpreads bool) (map[int]bool, bool) {
	return graph.viewedFromNoting(origins, throughSpreads, nil)
}

// viewedFromNoting is viewedFrom, handing note, when it's given, each value whose reach is Unknown and
// so makes the answer Unknown, with its reasons, in the order the walk meets them. A test asks it so a
// program-wide Unknown names its cause (record_slot_views_test.go); viewedFrom gives nil.
func (graph *allocationFlowGraph) viewedFromNoting(
	origins []ir.Expression,
	throughSpreads bool,
	note func(ir.Expression, []string),
) (map[int]bool, bool) {
	viewed := map[int]bool{}
	unknown := false
	queue := []int{}
	// reach is a value's reach, noted when it's Unknown. held is a value a viewed allocation holds: a
	// field, a spread, an element or a store, never an origin.
	reach := func(value ir.Expression, held bool) ir.AllocationSet {
		set := graph.ReachingAllocations(value)
		// A held value whose reach is empty and closes on noReachingAllocation alone reaches no
		// allocation, so it adds no site and leaves the answer known (Runtime's ruling on #y852c3c).
		// Every road in ReachingAllocations that gives up names its own reason: unknownAt's parameter or
		// write (shape_flow.go:130), a local or result with no tracked producer (:134), a recursive
		// projection receiver (:39), the projected reasons (projectedSources, :319 to :366, the receiver's
		// own carried along), and follow's missing expression, untracked allocation source, allocation
		// with no site identity, call with no tracked target, opaque closure and untracked source
		// (view_flow.go). Reasons are a set, deduplicated and sorted, so one reason alone means every leaf
		// was a non-allocation: a constant, undefined or null. A boxed constant element, a Union to
		// viewAggregate, is one.
		if held && len(set.Sites) == 0 && len(set.Reasons) == 1 && set.Reasons[0] == noReachingAllocation {
			return ir.AllocationSet{}
		}
		if set.Unknown && note != nil {
			note(value, set.Reasons)
		}
		return set
	}
	add := func(set ir.AllocationSet) {
		unknown = unknown || set.Unknown
		for _, site := range set.Sites {
			if !viewed[site] {
				viewed[site] = true
				queue = append(queue, site)
			}
		}
	}
	for _, origin := range origins {
		add(reach(origin, false))
	}
	index := graph.projectionIndex()
	for len(queue) != 0 {
		site := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if literal, ok := index.records[site]; ok {
			for _, field := range literal.Fields {
				if viewAggregate(field.Value) {
					add(reach(field.Value, true))
				}
			}
			if throughSpreads && literal.Spread != nil {
				add(reach(literal.Spread, true))
			}
		}
		if literal, ok := index.arrays[site]; ok {
			for _, element := range literal.Elements {
				// A boxed constant element is a Union here, reaches no site (follow's scalar constant case), and
				// reach skips it for its one closing reason.
				if viewAggregate(element) {
					add(reach(element, true))
				}
			}
		}
		for _, values := range index.stores[site] {
			for _, value := range values {
				if viewAggregate(value) {
					add(reach(value, true))
				}
			}
		}
	}
	return viewed, unknown
}

// Follow joined assignments, arguments and returns. An unmodeled producer is
// not evidence of a plain object: it falls back to the closed-world type set.
// plainClass says whether an instance of an Adamic class, by its one-based index,
// counts as plain: every one does for the library rule (everyClassPlain), and for
// the prototype member rule (lowering_spread_prototype_members.go) only one whose chain
// holds none of the view's fields on its prototype (prototypeFree).
// Mutates: active holds the nodes on the walk's path, each marked going in and deleted coming out, so the caller's
// set comes back as it went in.
func (graph *allocationFlowGraph) plainSpreadSources(
	expression ir.Expression,
	active map[int]bool,
	plainClass func(class int) bool,
) bool {
	sources := func(node int) bool {
		if _, unknownSource := graph.unknownAt(node); active[node] || unknownSource || len(graph.sources[node]) == 0 {
			return false
		}
		active[node] = true
		defer delete(active, node)
		for _, source := range graph.sources[node] {
			if !graph.plainSpreadSources(source, active, plainClass) {
				return false
			}
		}
		return true
	}
	switch source := expression.(type) {
	case ir.ObjectLiteral:
		// A spread result has already been checked at its own source. An accessor
		// literal's synthetic class holds its accessors as its own, which a spread copies.
		return source.Class == 0 || graph.program.Classes[source.Class-1].Literal || plainClass(source.Class)
	case ir.Undefined, ir.Null:
		return true
	case ir.Read:
		return sources(source.Local + 1)
	case ir.Call:
		targets := graph.program.CallTargets(source)
		if len(targets) == 0 {
			return false
		}
		for _, target := range targets {
			if !sources(graph.resultNode(target)) {
				return false
			}
		}
		return true
	case ir.CallClosure:
		targets := graph.program.ClosureTargets(source)
		if targets.Unknown || len(targets.Functions) == 0 {
			return false
		}
		for _, target := range targets.Functions {
			if !sources(graph.resultNode(target)) {
				return false
			}
		}
		return true
	case ir.Conditional:
		return graph.plainSpreadSources(source.WhenTrue, active, plainClass) &&
			graph.plainSpreadSources(source.WhenNot, active, plainClass)
	case ir.Coalesce:
		return graph.plainSpreadSources(source.Value, active, plainClass) &&
			graph.plainSpreadSources(source.Fallback, active, plainClass)
	case ir.Box:
		return graph.plainSpreadSources(source.Value, active, plainClass)
	case ir.Narrow:
		return graph.plainSpreadSources(source.Value, active, plainClass)
	case ir.Unwrap:
		return graph.plainSpreadSources(source.Value, active, plainClass)
	case ir.Defined:
		return graph.plainSpreadSources(source.Value, active, plainClass)
	case ir.CheckedCast:
		return graph.plainSpreadSources(source.Value, active, plainClass)
	default:
		// Every other expression isn't known to come only from plain-class literals.
	}
	return false
}

// prototypeFree is the prototype member rule's plainClass: a class is plain when neither it nor any
// base holds a getter, a setter or a method under a name in fields, so a spread of its instance
// copies every field the view declares. A static member is on the constructor, not the prototype,
// and the class lowering never lists one in Methods.
func (graph *allocationFlowGraph) prototypeFree(fields map[string]bool) func(class int) bool {
	return func(class int) bool {
		for holder := class; holder != 0; holder = graph.program.Classes[holder-1].Base {
			for _, accessor := range graph.program.Classes[holder-1].Accessors {
				if fields[accessor.Name] {
					return false
				}
			}
			for _, method := range graph.program.Classes[holder-1].Methods {
				if method >= 0 && fields[graph.program.Functions[method].MethodName] {
					return false
				}
			}
		}
		return true
	}
}
