package lower

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/system-inc/adamic/internal/ir"
)

// allocationFlowGraph is the shared may-flow graph used by graph regions and
// shape certification. It never changes ownership when queried.
type allocationFlowGraph struct {
	projection      *allocationProjection
	projectionReads map[int]ir.AllocationSet
	projectionBusy  map[int]bool
	// projectionFrames memoizes a projected query that isn't a bare Read, keyed by the expression, its
	// depth and the Reads and receivers busy around it (shape_flow.go's projectionFrame).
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
	// and reaches the site entry gives, which no allocation has (view_widened.go).
	entry func(ir.Expression) int
	// running is whether each function could run when the graph was built (runningFunctions): one
	// that couldn't had its writes, returns and calls left out, so checkFlowLiveness holds it to
	// that at the end of lowering.
	running []bool
	// recordWrites are the values recordValuesNode's sources hold, each with the write that stored
	// it, in the order collect met them, so recordValuesUnknown can name the first it can't place.
	recordWrites []recordWrite
}

// recordWrite is one value stored into a record, and where: the IR that stored it, in which function.
type recordWrite struct {
	value ir.Expression
	by    string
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

func newAllocationFlowGraph(program *ir.Program) *allocationFlowGraph {
	return collectAllocationFlowGraph(program, nil)
}

// newIterableViewFlowGraph is the graph the iterable view proof reads (checkIterableViews): the
// shared graph, but a nested function onlyCalledDirectly holds for takes its parameters from its
// calls' edges alone, as a module function does from its ir.Calls, since no call outside those edges
// can run it (#qk8rztp S3c-1). The exemption is the view proof's alone (Compiler's scope, which Lower
// took on #qk8rztp S3c): graph regions, shapes, library_spread and the other view passes build theirs
// with newAllocationFlowGraph and read what they read before. Moving it into the shared graph is a
// head of its own, with each consumer's delta and #0d8s5ff's inversion test.
func newIterableViewFlowGraph(program *ir.Program) *allocationFlowGraph {
	return collectAllocationFlowGraph(program, closureCallsOf(program))
}

// flowGraph is newAllocationFlowGraph for a lowering pass, and iterableViewFlowGraph is
// newIterableViewFlowGraph for one: each notes which functions the graph took to never run
// (noteFlowDead), so checkFlowLiveness can hold lowering to that once nothing more changes the
// program. Every graph lowering builds is built through one of them.
func (lowering *lowering) flowGraph(program *ir.Program) *allocationFlowGraph {
	return lowering.noteFlowDead(newAllocationFlowGraph(program))
}

func (lowering *lowering) iterableViewFlowGraph(program *ir.Program) *allocationFlowGraph {
	return lowering.noteFlowDead(newIterableViewFlowGraph(program))
}

// noteFlowDead adds the functions graph took to never run to flowDead, and hands graph back.
func (lowering *lowering) noteFlowDead(graph *allocationFlowGraph) *allocationFlowGraph {
	for function, running := range graph.running {
		if !running {
			if lowering.flowDead == nil {
				lowering.flowDead = map[int]bool{}
			}
			lowering.flowDead[function] = true
		}
	}
	return graph
}

// checkFlowLiveness reads, once nothing more changes the program, which functions can run, and
// fails if one a flow graph took to never run (dead, by index) is named now. Liveness is read when a
// graph is built, and a pass after that adding the first reference to a function would leave that
// function's writes out of what the graph's consumers were told: a missed writer, so a compiler bug,
// never a program to emit. A function made after the graph isn't in dead; its body was never in
// that graph at all, as before road 3.
//
// A function whose body is a first-link trap's stub alone (firstLinkStubBody) is passed over: the stub
// makes no write, return or call, and running it ends the program, so leaving it out of every graph is
// what the emitted program does, whatever names it after. A real body named after the build is still a
// compiler bug. On tsc's first link 22 closures of trapped units were taken dead, then named by view
// contracts' function tables (ViewContracts[].Functions) written after the graph was built, which
// abandoned the judgment as an Error (J-179c3ww, #wavembw wall 12 C).
func checkFlowLiveness(program *ir.Program, dead map[int]bool) error {
	running := runningFunctions(program)
	for function := range running {
		if dead[function] && running[function] && !firstLinkStubBody(program.Functions[function].Body) {
			return fmt.Errorf("lower: compiler bug: function %d was named after the flow graph was built", function)
		}
	}
	return nil
}

// collectAllocationFlowGraph collects the graph's edges. calls, when given, says which nested
// functions are only ever called directly, whose closures the MakeClosure arm then leaves alone.
func collectAllocationFlowGraph(program *ir.Program, calls *closureCalls) *allocationFlowGraph {
	graph := &allocationFlowGraph{
		program:           program,
		sources:           map[int][]ir.Expression{},
		unknownParameters: map[int]bool{},
		unknownWrites:     map[int]string{},
	}
	// pass hands a call's arguments to its target's parameters, by position. An omitted argument is
	// undefined where the parameter is optional or has a default: OptionalParameters is keyed by the
	// local the argument arrives in, a default's incoming local among them (functions.go's signature),
	// and the default itself is the Coalesce or Conditional the body declares over it. Undefined reaches
	// no allocation, and a parameter that only ever gets it still reaches none. A required or rest
	// parameter's omitted argument stays unknown, and so does any omitted argument where a spread may
	// move what lands at that position.
	pass := func(target int, arguments []ir.Expression, spread []bool) {
		function := &program.Functions[target]
		for index, parameter := range function.Parameters {
			switch {
			case index < len(arguments):
				graph.sources[parameter+1] = append(graph.sources[parameter+1], arguments[index])
			case function.OptionalParameters[parameter] && !slices.Contains(spread, true):
				graph.sources[parameter+
					1] = append(graph.sources[parameter+1], ir.Undefined{Of: program.Locals[parameter].Type})
			default:
				graph.unknownParameters[parameter+1] = true
			}
		}
	}
	// Every IR that stores into a record feeds recordValuesNode. Native writes a record in exactly these
	// places (emit_records.go, entries_records.go, emit_statements.go's writeProperty): a RecordLiteral's
	// entries, and its spread, which copies another record's values, already the node's; a RecordCall
	// set or defineHidden's value; a RecordCoalesce's fallback; an entries record (an ObjectLiteral with
	// Record) and its writes (a SetProperty with Record). Where the program makes an entries record at
	// all, writeProperty stores any field write through a record that reaches it, so every SetProperty's
	// value is a record's too; those wait in fieldWrites until the walk knows.
	entriesRecords := false
	type fieldWrite struct {
		write    recordWrite
		function int
	}
	var fieldWrites []fieldWrite
	collect := func(body []ir.Statement, function int) {
		walk(body, func(node any) bool {
			graph.noteWrites(reflect.ValueOf(node))
			switch walked := node.(type) {
			case ir.RecordLiteral:
				for _, entry := range walked.Entries {
					graph.noteRecordWrite(entry.Value, "a record literal's entry", function)
				}
			case ir.RecordCall:
				if (walked.Method == "set" || walked.Method == "defineHidden") && len(walked.Arguments) == 3 {
					graph.noteRecordWrite(walked.Arguments[2], "a record "+walked.Method, function)
				}
			case ir.RecordCoalesce:
				graph.noteRecordWrite(walked.Value, "a record ??=", function)
			case ir.ObjectLiteral:
				if walked.Record {
					entriesRecords = true
					for _, field := range walked.Fields {
						graph.noteRecordWrite(field.Value, "an entries record literal's field "+field.Name, function)
					}
				}
			case ir.SetProperty:
				if walked.Record {
					graph.noteRecordWrite(walked.Value, "an entries record write of "+walked.Name, function)
				} else {
					fieldWrites = append(fieldWrites, fieldWrite{write: recordWrite{
						value: walked.Value,
						by:    "a field write of " + walked.Name + ", which a record may take",
					}, function: function})
				}
			case ir.BoundClosure:
				for _, parameter := range program.Functions[walked.Function].Parameters {
					graph.unknownParameters[parameter+1] = true
				}
			case ir.MakeClosure:
				// Callback invocations are outside the collected call edges, unless every call of the
				// closure is one of them (onlyCalledDirectly, the view proof's alone).
				if calls != nil && calls.onlyCalledDirectly(walked.Function) {
					break
				}
				for _, parameter := range program.Functions[walked.Function].Parameters {
					graph.unknownParameters[parameter+1] = true
				}
			case ir.Declare:
				// Road 7: a cell made before its declaration runs, so hoisted functions can capture it
				// (nested_functions.go's preallocateNestedBindings, locals.go's definite-assignment let),
				// holds no value until an Assign makes it ready, and it's no source. A read before that
				// stops (readiness.go), and a local only ever declared this way still has no producer.
				if walked.Uninitialized && walked.Value == nil {
					break
				}
				graph.sources[walked.Local+1] = append(graph.sources[walked.Local+1], walked.Value)
			case ir.Assign:
				graph.sources[walked.Local+1] = append(graph.sources[walked.Local+1], walked.Value)
			case ir.Return:
				if function >= 0 {
					graph.sources[graph.resultNode(
						function,
					)] = append(graph.sources[graph.resultNode(function)], walked.Value)
				}
			case ir.Call:
				for _, target := range program.CallTargets(walked) {
					if target < 0 || target >= len(program.Functions) {
						continue
					}
					pass(target, walked.Arguments, walked.Spread)
				}
			case ir.CallClosure:
				targets := program.ClosureTargets(walked)
				if targets.Unknown {
					// Opaque function values are a documented leak-only frontier.
					break
				}
				for _, target := range targets.Functions {
					pass(target, walked.Arguments, walked.Spread)
				}

			}
			return true
		})
	}
	collect(program.Main, -1)
	// A function that never runs makes none of its writes, returns or calls (runningFunctions). This
	// and calls' exemption agree, so neither needs anything of the other. A call can run a function
	// onlyCalledDirectly holds for only through a MakeClosure of it, a Read of its binding, whose
	// Declare holds that MakeClosure, or a ClosureSelf in its group, each of whose members is made the
	// same way; a MakeClosure names its function, so any function such a call can run is running. A
	// call the exemption accounts for in a body left out here never runs, so the edge it would have
	// collected passes nothing.
	graph.running = runningFunctions(program)
	for index, function := range program.Functions {
		if !graph.running[index] {
			continue
		}
		collect(function.Body, index)
	}
	if entriesRecords {
		for _, field := range fieldWrites {
			graph.noteRecordWrite(field.write.value, field.write.by, field.function)
		}
	}
	// Outside code calls the entry module's exported functions (the JavaScript backend's
	// ModuleExports, wasm32's handleRequest) with anything, so every parameter of one is unknown,
	// rest included, whatever the program's own calls pass it. An export held in a global (Function
	// is -1) is a function value, whose parameters MakeClosure already marks.
	for _, export := range program.Exports {
		if export.Function < 0 || export.Function >= len(program.Functions) {
			continue
		}
		for _, parameter := range program.Functions[export.Function].Parameters {
			graph.unknownParameters[parameter+1] = true
		}
	}
	return graph
}

// functionReferenceFields are the IR fields that name a function, as type and field, each with what
// its value is offset by: one for a field that holds an index plus one, zero for one that holds the
// index. A count or a slice of them, or a map whose keys or values are, names every function in it.
// TestFunctionReferenceFieldsAreEveryFunctionField holds every IR field whose name says it may hold
// a function to this table or to its own list of fields that don't.
var functionReferenceFields = map[string]int{
	// Calls: a direct or virtual call's function (a virtual call's targets are MethodTargets'),
	// a sibling call's code, a sort's named comparator, a generator's step.
	"Call.Function":           0,
	"CallClosure.Direct":      1,
	"ArraySort.Comparator":    0,
	"GeneratorNext.Functions": 0,
	"IteratorNext.Function":   0,
	// Function values and method tables: each is a road an opaque call can run it by.
	"MakeClosure.Function":           0,
	"BoundClosure.Function":          0,
	"BoundMethod.Factory":            0,
	"Method.Function":                0,
	"ObjectLiteral.SpreadGetters":    0,
	"Class.Constructor":              0,
	"Class.Methods":                  0,
	"Accessor.Getter":                0,
	"Accessor.Setter":                0,
	"Local.NestedFunction":           1,
	"Local.ConstantClosure":          1,
	"ViewContract.Functions":         0,
	"Program.MethodTargets":          0,
	"Program.StructuralMethodThunks": 0,
	// Entries outside code calls: the entry module's exports (the JavaScript backend's
	// ModuleExports, wasm32's handleRequest), and the async module body Main moves into.
	"Export.Function":    0,
	"Program.AsyncEntry": 1,
	// A delegate's method, which Apple calls and nothing in the program does (ir.DelegateMethod).
	"DelegateMethod.Function": 0,
	// Lowering's own links between functions, kept though none of them is a call, since a field
	// that may name a function counts.
	"Function.ForwardsArguments":     1,
	"Function.NestedParent":          1,
	"Function.ForwardedNestedParent": 1,
	"Function.ReferenceParents":      1,
}

// runningFunctions is whether each function can run: whether any field functionReferenceFields
// names, anywhere in the program (Main, every function's body and its own fields, the classes,
// locals, exports, view contracts and the program's tables), names it. One that nothing names is
// no call's target, no function value, no method and no entry, so nothing runs it. An opaque call
// (a CallClosure whose targets are Unknown) runs only a function value that exists, and a function
// value is only ever made by MakeClosure or BoundClosure, or found in a method table, all of them
// counted here, so no opaque call reaches one either. FunctionTypeTargets isn't counted: it is every
// function a checker function type could be by assignability alone, and a function becomes a value
// only through those nodes. A function named only from the body of one that never runs is still
// kept, since the names are read from every body: that keeps more than it must, and is the cheaper
// of the two, with no fixed point to reach.
func runningFunctions(program *ir.Program) []bool {
	running := make([]bool, len(program.Functions))
	mark := func(held int64, offset int) {
		if function := held - int64(offset); function >= 0 && function < int64(len(running)) {
			running[function] = true
		}
	}
	// record reads an index of any integer width, signed or not, so a field whose type is narrower
	// than int, or a named integer type, still names its function.
	var record func(reflect.Value, int)
	record = func(value reflect.Value, offset int) {
		switch value.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			mark(value.Int(), offset)
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
			// Past len(running)+offset it names no function, and it could overflow int64.
			if held := value.Uint(); held <= uint64(len(running)+offset) {
				mark(int64(held), offset)
			}
		case reflect.Slice, reflect.Array:
			for index := 0; index < value.Len(); index++ {
				record(value.Index(index), offset)
			}
		case reflect.Map:
			entries := value.MapRange()
			for entries.Next() {
				record(entries.Key(), offset)
				record(entries.Value(), offset)
			}
		}
	}
	// plan is, for each struct type met, its fields that name a function and its fields that can hold
	// more of the program, so each field's name is looked up once per type, not once per node.
	type reference struct{ field, offset int }
	type plan struct {
		references []reference
		nested     []int
	}
	plans := map[reflect.Type]*plan{}
	planOf := func(structure reflect.Type) *plan {
		if known, ok := plans[structure]; ok {
			return known
		}
		made := &plan{}
		for index := 0; index < structure.NumField(); index++ {
			if offset, names := functionReferenceFields[structure.Name()+"."+structure.Field(index).Name]; names {
				made.references = append(made.references, reference{field: index, offset: offset})
			}
			if holdsProgram(structure.Field(index).Type) {
				made.nested = append(made.nested, index)
			}
		}
		plans[structure] = made
		return made
	}
	type pointer struct {
		of      reflect.Type
		address uintptr
	}
	seen := map[pointer]bool{}
	var visit func(reflect.Value)
	visit = func(value reflect.Value) {
		switch value.Kind() {
		case reflect.Interface:
			if !value.IsNil() {
				visit(value.Elem())
			}
		case reflect.Pointer:
			if value.IsNil() || seen[pointer{value.Type(), value.Pointer()}] {
				return
			}
			seen[pointer{value.Type(), value.Pointer()}] = true
			visit(value.Elem())
		case reflect.Slice, reflect.Array:
			if holdsProgram(value.Type().Elem()) {
				for index := 0; index < value.Len(); index++ {
					visit(value.Index(index))
				}
			}
		case reflect.Map:
			if holdsProgram(value.Type().Key()) || holdsProgram(value.Type().Elem()) {
				entries := value.MapRange()
				for entries.Next() {
					visit(entries.Key())
					visit(entries.Value())
				}
			}
		case reflect.Struct:
			fields := planOf(value.Type())
			for _, named := range fields.references {
				record(value.Field(named.field), named.offset)
			}
			for _, index := range fields.nested {
				visit(value.Field(index))
			}
		}
	}
	visit(reflect.ValueOf(program).Elem())
	return running
}

// holdsProgram is whether a value of the type can hold a struct, and so a field that names a function.
func holdsProgram(of reflect.Type) bool {
	switch of.Kind() {
	case reflect.Interface, reflect.Pointer, reflect.Struct:
		return true
	case reflect.Slice, reflect.Array:
		return holdsProgram(of.Elem())
	case reflect.Map:
		return holdsProgram(of.Key()) || holdsProgram(of.Elem())
	}
	return false
}

// closureCalls is what onlyCalledDirectly reads off a lowered program, in one walk of it: for each
// function, whether it is one the exemption may take, whether some node runs it outside any call's
// edges, how many times its closure value is used, and how many of those uses are accounted for as
// a direct call of it or its one binding.
type closureCalls struct {
	candidates map[int]bool
	escapes    map[int]bool
	uses       map[int]int
	accounted  map[int]int
}

// onlyCalledDirectly says that every call that can run function is an edge the graph collects, so its
// parameters' sources are its calls' arguments and nothing else (Lower's predicate on #qk8rztp S3c,
// scoped to the view proof by Compiler's ruling). It is #0d8s5ff's concern turned around: the
// MakeClosure arm marks a closure's parameters unknown because something the graph doesn't name might
// call it, and this answers yes only where nothing can, so the inversion #0d8s5ff owes isn't needed
// first. It holds for a function declared inside a function by name, nestedDeclarations' or a generic
// one's instance, that neither suspends nor takes a rest parameter, when:
//
//   - every MakeClosure of it, and every Read of the local its declaration binds it to, is the Closure
//     operand of a CallClosure whose ClosureTargets is exactly that function, never Unknown, with no
//     spread, not a bound closure's kept call and not optional;
//   - or is that binding's own Declare;
//   - every ClosureSelf in its body is the carrier of a CallClosure whose targets are bounded: its own
//     recursion, or a sibling's call through the group's shared cells, each an edge the graph
//     collects;
//   - the binding is written nowhere but its Declare;
//   - and nothing else names it as code to run: no BoundClosure, BoundMethod, method table, getter or
//     sort comparator.
//
// Any other node holding one of those values, an Effects or an argument among them, is a use not
// accounted for, so the answer is no and the parameters stay unknown, today's answer, which fails
// closed. An arrow or a function expression keeps today's answer too: a program arrow kept in a
// local stays a function value whose callers the proof doesn't see (iterable_views_test.go).
func (calls *closureCalls) onlyCalledDirectly(function int) bool {
	return calls.candidates[function] && !calls.escapes[function] && calls.uses[function] == calls.accounted[function]
}

// closureCallsOf walks program once for onlyCalledDirectly. A nested declaration's binding is the
// Declare of its local to its MakeClosure, which nestedDeclarations' prologue makes.
func closureCallsOf(program *ir.Program) *closureCalls {
	calls := &closureCalls{
		candidates: map[int]bool{},
		escapes:    map[int]bool{},
		uses:       map[int]int{},
		accounted:  map[int]int{},
	}
	for index, function := range program.Functions {
		calls.candidates[index] = function.NestedParent != 0 && function.RestElement == 0 && !function.Suspends()
	}
	bindings := map[int]int{}
	bound := func(node any) bool {
		if declared, isDeclare := node.(ir.Declare); isDeclare {
			if made, isMade := declared.Value.(ir.MakeClosure); isMade &&
				program.Locals[declared.Local].NestedFunction == made.Function+1 {
				bindings[declared.Local] = made.Function
			}
		}
		return true
	}
	walk(program.Main, bound)
	for _, function := range program.Functions {
		walk(function.Body, bound)
	}
	writes := map[int]int{}
	visit := func(function int) func(node any) bool {
		return func(node any) bool {
			localWrites(node, func(local int) {
				if _, isBinding := bindings[local]; isBinding {
					writes[local]++
				}
			})
			switch walked := node.(type) {
			case ir.MakeClosure:
				calls.uses[walked.Function]++
			case ir.Read:
				if target, isBinding := bindings[walked.Local]; isBinding {
					calls.uses[target]++
				}
			case ir.ClosureSelf:
				if function >= 0 {
					calls.uses[function]++
				}
			case ir.Declare:
				if made, isMade := walked.Value.(ir.MakeClosure); isMade {
					if target, isBinding := bindings[walked.Local]; isBinding && target == made.Function {
						calls.accounted[target]++
					}
				}
			case ir.CallClosure:
				targets := program.ClosureTargets(walked)
				if (slices.Contains(walked.Spread, true) || walked.Bound || walked.Optional) && !targets.Unknown {
					// Its edges feed parameters by position, which a spread doesn't keep.
					for _, target := range targets.Functions {
						calls.escapes[target] = true
					}
				}
				switch closure := walked.Closure.(type) {
				case ir.ClosureSelf:
					if function >= 0 && !targets.Unknown {
						calls.accounted[function]++
					}
				case ir.MakeClosure:
					if !targets.Unknown && len(targets.Functions) == 1 && targets.Functions[0] == closure.Function {
						calls.accounted[closure.Function]++
					}
				case ir.Read:
					if target, isBinding := bindings[closure.Local]; isBinding &&
						!targets.Unknown &&
						len(targets.Functions) == 1 &&
						targets.Functions[0] == target {
						calls.accounted[target]++
					}
				}
			case ir.BoundClosure:
				calls.escapes[walked.Function] = true
			case ir.BoundMethod:
				calls.escapes[walked.Factory] = true
			case ir.ObjectLiteral:
				for _, method := range walked.Methods {
					calls.escapes[method.Function] = true
				}
				for _, getter := range walked.SpreadGetters {
					calls.escapes[getter] = true
				}
			case ir.ArraySort:
				if walked.Callback == nil {
					// A named comparator, run by the sort with no closure of its own.
					for _, target := range program.ClosureTargets(walked).Functions {
						calls.escapes[target] = true
					}
				}
			}
			return true
		}
	}
	walk(program.Main, visit(-1))
	for index, function := range program.Functions {
		walk(function.Body, visit(index))
	}
	for local, function := range bindings {
		if writes[local] != 1 {
			calls.escapes[function] = true
		}
	}
	return calls
}

// flowLocalWrites is how collect takes every IR field that writes a local, by type and field: empty for
// one whose node's Value is the local's source (Declare and Assign, collect's own cases), and
// otherwise why the local is an unknown write. Its rows are exactly local_uses.go's localFields'
// write rows (TestLocalWritesAreLocalFieldsWrites), so an IR node that comes to write a local is
// classified here before it can leave a local with only some of its writers.
var flowLocalWrites = map[string]string{
	"Declare.Local": "",
	"Assign.Local":  "",
	// Each step writes the element into Local, or destructures it into Pattern's locals, a Binding
	// each, Local unused then. A for-in is a ForOf too, over its object's keys.
	"ForOf.Local":    "a for-of binding takes each element",
	"Binding.Local":  "a for-of binding takes each element",
	"Try.CatchLocal": "a catch binding takes what was thrown",
}

// writeFields is, for each struct type noteWrites has met, which of its fields write a local by a
// row of flowLocalWrites with a reason, and which hold plain structs to look into, worked out once a type.
var writeFields sync.Map // reflect.Type to writeFieldsOf

type writeFieldsOf struct {
	writes []writeField
	inner  []int
}

type writeField struct {
	index int
	name  string
	why   string
}

func writeFieldsFor(of reflect.Type) writeFieldsOf {
	if known, ok := writeFields.Load(of); ok {
		held, isFields := known.(writeFieldsOf)
		if !isFields {
			// Invariant: writeFieldsFor is writeFields' only writer, and it stores a writeFieldsOf.
			panic(fmt.Sprintf("writeFields holds a %T for %v", known, of))
		}
		return held
	}
	fields := writeFieldsOf{}
	for index := 0; index < of.NumField(); index++ {
		field := of.Field(index)
		name := of.Name() + "." + field.Name
		switch {
		case field.Type.Kind() == reflect.Int && flowLocalWrites[name] != "":
			fields.writes = append(fields.writes, writeField{index: index, name: name, why: flowLocalWrites[name]})
		case field.Type.Kind() == reflect.Struct && !irNode(field.Type),
			field.Type.Kind() == reflect.Slice &&
				field.Type.Elem().Kind() == reflect.Struct &&
				!irNode(field.Type.Elem()):
			fields.inner = append(fields.inner, index)
		}
	}
	writeFields.Store(of, fields)
	return fields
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
		// declaration over its incoming argument (functions.go's lowerBody) is one. A non-null
		// assertion lowers to Value ?? panic (non_null.go), which hands on Value itself or stops,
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

// assignAllocationSites uses graph regions' numbering for programs without cycle
// seeds too. Existing numbered programs are left unchanged. It reports whether it numbered.
// Mutates: program is the lowered program whose Main and function bodies this numbers in place.
func assignAllocationSites(program *ir.Program) bool {
	numbered := false
	inspect := func(node any) bool {
		value := reflect.ValueOf(node)
		if value.IsValid() && value.Kind() == reflect.Struct {
			if field := value.FieldByName("GraphTypes"); field.IsValid() {
				ids, isIds := field.Interface().([]int)
				if !isIds {
					// Invariant: every statement and expression carrying GraphTypes holds its site ids as a []int.
					panic(fmt.Sprintf("%T's GraphTypes is a %s", node, field.Type()))
				}
				numbered = numbered || len(ids) > 0 && ids[len(ids)-1] < 0
			}
		}
		return true
	}
	walk(program.Main, inspect)
	for _, function := range program.Functions {
		walk(function.Body, inspect)
	}
	if numbered {
		return false
	}
	next := 0
	numberStatements := func(statements []ir.Statement) []ir.Statement {
		numberedCopy := graphAllocationSites(reflect.ValueOf(statements), &next).Interface()
		kept, isStatements := numberedCopy.([]ir.Statement)
		if !isStatements {
			// Invariant: graphAllocationSites copies a slice as a slice of its own type.
			panic(fmt.Sprintf("graphAllocationSites made a %T of a statement list", numberedCopy))
		}
		return kept
	}
	program.Main = numberStatements(program.Main)
	for index := range program.Functions {
		program.Functions[index].Body = numberStatements(program.Functions[index].Body)
	}
	return true
}
