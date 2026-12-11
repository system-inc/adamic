package lower

import (
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// projectionFramesOpened, when a test sets it, counts the projected queries computed rather than read
// from a memo, so a pin bounds the work itself instead of a clock that a loaded box can miss
// (#tzy22kd). It's nil outside that test.
var projectionFramesOpened atomic.Pointer[atomic.Int64]

// noReachingAllocation is the reason a reach that found no allocation site closes on.
const noReachingAllocation = "no reaching allocation established"

// ReachingAllocations queries the shared graph without selecting graph ownership.
// Unknown frontiers retain checks. Joined assignments, returns and arguments use
// the same edges as the graph-regions analysis.
func (graph *allocationFlowGraph) ReachingAllocations(expression ir.Expression) ir.AllocationSet {
	return graph.reachingAllocations(expression, true, 0)
}

func (graph *allocationFlowGraph) reachingAllocations(
	expression ir.Expression,
	project bool,
	depth int,
) (result ir.AllocationSet) {
	if read, ok := expression.(ir.Read); ok && project {
		if graph.projectionReads == nil {
			graph.projectionReads = map[int]ir.AllocationSet{}
			graph.projectionBusy = map[int]bool{}
		}
		if cached, ok := graph.projectionReads[read.Local]; ok {
			return cached
		}
		if graph.projectionBusy[read.Local] {
			return ir.AllocationSet{Unknown: true, Reasons: []string{"recursive projection receiver not certified"}}
		}
		graph.projectionBusy[read.Local] = true
		defer func() { delete(graph.projectionBusy, read.Local); graph.projectionReads[read.Local] = result }()
	} else if project {
		// A projected query of any other receiver-shaped expression is a function of the expression, its
		// depth and which Reads are busy around it: projectionReads is written once, so a later query
		// reads what this one did, and a busy Read is the only thing that can cut it differently. So it's
		// computed once per key. Without this, a function that recurses on a field of its own parameter
		// seen through a cast (binder.ts's isNarrowableOperand, `isNarrowableOperand((expr as
		// BinaryExpression).left)`) reopens a frame for the cast receiver at every level, once per
		// recursive call, fan-out^32 before the depth cap, and lowering never finished (#tzy22kd).
		//
		// The memo alone doesn't cut a cycle between two such receivers: each level is a deeper frame, so
		// two receivers whose fields' sources are each other (a projection of x reaches y's receiver, and
		// y's reaches x's) reopen a fresh frame at every level, fan-out^32 before the depth cap. On tsc's
		// whole program that ran the first link's 55 minutes (#r1ef873). So a receiver already open on the
		// stack, at any depth, answers Unknown, as a busy Read does, and Unknown keeps the checks.
		//
		// Every receiver is keyed, whatever it's rooted in. The cut first missed receivers rooted in a
		// call, then a third shape outside the roots it listed (#r1ef873, row 1 at 706ec6a0), each one
		// reopened under itself because it had no key. So the frame's key no longer asks which roots are
		// known: a value the cut can't name is one it can't stop, and naming every value is how it fails
		// closed by construction rather than by list.
		key, open := graph.projectionFrame(expression, depth)
		if graph.projectionFrames == nil {
			graph.projectionFrames = map[string]ir.AllocationSet{}
		}
		if cached, ok := graph.projectionFrames[key]; ok {
			return cached
		}
		if graph.projectionOpen == nil {
			graph.projectionOpen = map[string]bool{}
		}
		if graph.projectionOpen[open] {
			return ir.AllocationSet{Unknown: true, Reasons: []string{"recursive projection receiver not certified"}}
		}
		graph.projectionOpen[open] = true
		defer func() { delete(graph.projectionOpen, open); graph.projectionFrames[key] = result }()
	}
	if counter := projectionFramesOpened.Load(); counter != nil && project {
		counter.Add(1)
	}
	result = ir.AllocationSet{}
	sites, visited, reasons := map[int]bool{}, map[int]bool{}, map[string]bool{}
	// followed is each receiver-shaped value this query already followed, by value and level: a second
	// follow adds only the sites, reasons and demands the first did, since nothing between them changes
	// what it reads (a nested Read projection clears its busy mark before follow resumes).
	followed := map[string]bool{}
	queue := []int{}
	demand := func(node int) {
		if !visited[node] {
			visited[node] = true
			queue = append(queue, node)
		}
	}
	unknown := func(reason string) { result.Unknown = true; reasons[reason] = true }
	var follow func(ir.Expression, int)
	follow = func(value ir.Expression, level int) {
		if key, keyed := projectionValueKey(value); keyed {
			key = strconv.Itoa(level) + " " + key
			if followed[key] {
				return
			}
			followed[key] = true
		}
		if graph.entry != nil {
			if site := graph.entry(value); site != 0 {
				sites[site] = true
				return
			}
		}
		if project {
			sources, reasons, recognized := graph.projectedSources(value, level)
			if recognized {
				for _, reason := range reasons {
					unknown(reason)
				}
				for _, source := range sources {
					follow(source, level+1)
				}
				return
			}
			switch wrapper := value.(type) {
			case ir.Conditional:
				follow(wrapper.WhenTrue, level)
				follow(wrapper.WhenNot, level)
				return
			case ir.Box:
				follow(wrapper.Value, level)
				return
			case ir.Narrow:
				follow(wrapper.Value, level)
				return
			case ir.Unwrap:
				follow(wrapper.Value, level)
				return
			case ir.CheckedCast:
				follow(wrapper.Value, level)
				return
			default:
				// Every other value is no wrapper, so the graph follows it as itself below.
			}
		}
		graph.follow(value, func(site int) { sites[site] = true }, demand, unknown)
	}
	follow(expression, depth)
	for len(queue) != 0 {
		node := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if why, unknownSource := graph.unknownAt(node); unknownSource {
			unknown(why)
		}
		sources := graph.sources[node]
		if len(sources) == 0 {
			unknown("local or result has no tracked producer")
		}
		for _, source := range sources {
			follow(source, depth)
		}
	}
	// viewedFrom reads this reason, alone, as proof that every leaf the query met was a non-allocation
	// (a constant, undefined or null), since each road here that gives up names its own reason. So a new
	// road that gives up must add a reason of its own, or viewedFrom will skip what it couldn't place.
	if len(sites) == 0 {
		unknown(noReachingAllocation)
	}
	for site := range sites {
		result.Sites = append(result.Sites, site)
	}
	for reason := range reasons {
		result.Reasons = append(result.Reasons, reason)
	}
	sort.Ints(result.Sites)
	sort.Strings(result.Reasons)
	return result
}

// projectionFrame is the memo key of a projected query: the expression, its depth, and the Reads and
// receivers busy around it, sorted, since either cuts what the query can follow, and the expression's own
// value key, which the open-receiver guard reads. Every expression has both: the value key spells it whole,
// every field of every node printed, so two share a key only when they're the same value.
func (graph *allocationFlowGraph) projectionFrame(expression ir.Expression, depth int) (string, string) {
	key := fmt.Sprintf("%#v", expression)
	busy := make([]int, 0, len(graph.projectionBusy))
	for local := range graph.projectionBusy {
		busy = append(busy, local)
	}
	sort.Ints(busy)
	open := make([]string, 0, len(graph.projectionOpen))
	for receiver := range graph.projectionOpen {
		open = append(open, receiver)
	}
	sort.Strings(open)
	var builder strings.Builder
	builder.WriteString(strconv.Itoa(depth))
	for _, local := range busy {
		builder.WriteString(",")
		builder.WriteString(strconv.Itoa(local))
	}
	for _, receiver := range open {
		builder.WriteString(";")
		builder.WriteString(receiver)
	}
	builder.WriteString(" ")
	builder.WriteString(key)
	return builder.String(), key
}

// projectionValueKey is follow's key for a value it already followed at a level, which only saves work:
// it spells a receiver-shaped value whole, every field of every node printed, so two values share a key
// only when they're the same value: a Read or a call, a property or a constant element of one, and the
// wrappers follow looks through. Anything else has no key and is followed again. The memo and the
// open-receiver cut don't read it: projectionFrame keys every expression (#r1ef873).
func projectionValueKey(value ir.Expression) (string, bool) {
	for node := value; ; {
		switch current := node.(type) {
		case ir.Read, ir.Call, ir.CallClosure:
			return fmt.Sprintf("%#v", value), true
		case ir.Property:
			node = current.Object
		case ir.ArrayIndex:
			if _, constant := current.Index.(ir.NumberConstant); !constant {
				return "", false
			}
			node = current.Array
		case ir.Box:
			node = current.Value
		case ir.Narrow:
			node = current.Value
		case ir.Unwrap:
			node = current.Value
		case ir.CheckedCast:
			node = current.Value
		default:
			return "", false
		}
	}
}

// rewriteShapeStatements preserves the IR tree's containers and rewrites only
// interface-held nodes, so metadata never becomes an executable expression.
func rewriteShapeStatements(body []ir.Statement, rewrite func(ir.Node) ir.Node) []ir.Statement {
	var transform func(reflect.Value) reflect.Value
	transform = func(value reflect.Value) reflect.Value {
		switch value.Kind() {
		case reflect.Interface:
			if value.IsNil() {
				return value
			}
			mapped := transform(value.Elem())
			held, isNode := mapped.Interface().(ir.Node)
			if !isNode {
				// Invariant: the IR's only interfaces are ir.Expression and ir.Statement, and what either holds
				// is an ir.Node.
				panic(fmt.Sprintf("rewriteShapeStatements: an interface in the IR holds a %T", mapped.Interface()))
			}
			result := reflect.New(value.Type()).Elem()
			result.Set(reflect.ValueOf(rewrite(held)))
			return result
		case reflect.Struct:
			result := reflect.New(value.Type()).Elem()
			for index := 0; index < value.NumField(); index++ {
				result.Field(index).Set(transform(value.Field(index)))
			}
			return result
		case reflect.Slice:
			if value.IsNil() {
				return value
			}
			result := reflect.MakeSlice(value.Type(), value.Len(), value.Len())
			for index := 0; index < value.Len(); index++ {
				result.Index(index).Set(transform(value.Index(index)))
			}
			return result
		default:
			return value
		}
	}
	transformed := transform(reflect.ValueOf(body)).Interface()
	rewritten, isStatements := transformed.([]ir.Statement)
	if !isStatements {
		// Invariant: transform gives back a value of the type it was handed, and it was handed a []ir.Statement.
		panic(fmt.Sprintf("rewriteShapeStatements: the rewritten body is a %T", transformed))
	}
	return rewritten
}

// Projection is queried only by shape proofs. Graph-regions traversal stays unchanged.
type allocationProjection struct {
	records       map[int]ir.ObjectLiteral
	arrays        map[int]ir.ArrayLiteral
	stores        map[int]map[string][]ir.Expression
	opaque        map[string]bool
	opaqueSources map[string][]ir.Expression
	arrayMutation bool
	opaqueCalls   bool
}

func (graph *allocationFlowGraph) projectionIndex() *allocationProjection {
	if graph.projection != nil {
		return graph.projection
	}
	index := &allocationProjection{
		records:       map[int]ir.ObjectLiteral{},
		arrays:        map[int]ir.ArrayLiteral{},
		stores:        map[int]map[string][]ir.Expression{},
		opaque:        map[string]bool{},
		opaqueSources: map[string][]ir.Expression{},
	}
	graph.projection = index
	stores := []ir.SetProperty{}
	collect := func(node any) bool {
		switch value := node.(type) {
		case ir.ObjectLiteral:
			if len(value.GraphTypes) > 0 {
				index.records[value.GraphTypes[len(value.GraphTypes)-1]] = value
			}
		case ir.ArrayLiteral:
			if len(value.GraphTypes) > 0 {
				index.arrays[value.GraphTypes[len(value.GraphTypes)-1]] = value
			}
		case ir.SetProperty:
			stores = append(stores, value)
		case ir.SetIndex, ir.ArrayPush, ir.ArraySplice, ir.ArrayPop:
			index.arrayMutation = true
		case ir.CallClosure, ir.ObjectCall, ir.GeneratorNext, ir.IteratorNext, ir.Yield:
			index.opaqueCalls = true
		}
		return true
	}
	walk(graph.program.Main, collect)
	for _, function := range graph.program.Functions {
		walk(function.Body, collect)
	}
	for _, store := range stores {
		receiver := graph.reachingAllocations(store.Object, false, 0)
		if receiver.Unknown || store.Uninitialized {
			index.opaque[store.Name] = true
			index.opaqueSources[store.Name] = append(index.opaqueSources[store.Name], store.Object, store.Value)
		}
		for _, site := range receiver.Sites {
			if index.stores[site] == nil {
				index.stores[site] = map[string][]ir.Expression{}
			}
			index.stores[site][store.Name] = append(index.stores[site][store.Name], store.Value)
		}
	}
	return index
}

// projectedSources joins initial fields and all visible stores across all paths.
// An opaque receiver can alias any allocation; its field name stays unknown.
func (graph *allocationFlowGraph) projectedSources(
	expression ir.Expression,
	depth int,
) ([]ir.Expression, []string, bool) {
	projected := expression
	if read, ok := expression.(ir.ViewElement); ok {
		projected = ir.ArrayIndex{Array: read.Array, Index: read.Index, Relative: read.Relative}
	}
	var receiver ir.Expression
	name := ""
	array := false
	element := 0
	switch value := projected.(type) {
	case ir.Property:
		receiver, name = value.Object, value.Name
	case ir.ArrayIndex:
		receiver = value.Array
		array = true
		key, ok := value.Index.(ir.NumberConstant)
		if !ok || key.Value < 0 || key.Value != float64(int(key.Value)) || value.Relative {
			return nil, []string{"dynamic or relative element key not certified"}, true
		}
		element = int(key.Value)
		name = strconv.Itoa(element)
	default:
		return nil, nil, false
	}
	if depth >= 32 {
		return nil, []string{"recursive projection depth not certified"}, true
	}
	index := graph.projectionIndex()
	sources := []ir.Expression{}
	reasons := []string{}
	if index.opaqueCalls {
		reasons = append(reasons, "opaque call may mutate projected fields")
	}
	if index.opaque[name] {
		reasons = append(reasons, "field store has opaque receiver or clears readiness: "+name)
	}
	if array && index.arrayMutation {
		reasons = append(reasons, "array mutation prevents element certificate")
	}
	bases := graph.reachingAllocations(receiver, true, depth+1)
	reasons = append(reasons, bases.Reasons...)
	for _, site := range bases.Sites {
		found := false
		if literal, ok := index.records[site]; ok {
			if literal.Spread != nil {
				reasons = append(reasons, "spread field projection not certified")
			}
			for _, field := range literal.Fields {
				if field.Name == name {
					sources = append(sources, field.Value)
					found = true
				}
			}
		}
		if literal, ok := index.arrays[site]; ok && array {
			if len(literal.Spread) > 0 {
				reasons = append(reasons, "spread element projection not certified")
			}
			if element < len(literal.Elements) {
				sources = append(sources, literal.Elements[element])
				found = true
			}
		}
		if !found {
			reasons = append(reasons, "projected field absent or allocation not modeled: "+name)
		}
		sources = append(sources, index.stores[site][name]...)
	}
	return sources, reasons, true
}
