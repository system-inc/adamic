package lower

import (
	"fmt"
	"reflect"
	"slices"
	"sync"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// recordWrite is one value stored into a record, and where: the IR that stored it, in which function.
type recordWrite struct {
	value ir.Expression
	by    string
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
				default:
					// Every other callee is no call this accounts to one known target.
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
