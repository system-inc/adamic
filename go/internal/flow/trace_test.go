package flow

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// point is one instruction of one graph: the function (-1 for the top level) and its id.
type point struct {
	function    int
	instruction InstructionId
}

// Every path Node takes through a program is a path in the graph. Reaching definitions and the
// verifier run over the graph Build made, so they agree with a wrong edge; this holds the edges to
// what runs. The JavaScript backend marks every point the graph has an instruction for, and each
// call's sequence of marks must walk the graph: from one instruction to the next in its block, or
// from a block's last to the first of a block its terminal reaches through blocks that run nothing.
// A program that finishes must end every call where the graph returns.
func checkGraphPathsProgram(test *testing.T, path string) {
	test.Helper()
	// The walk follows points and calls and passes over what was mutated, so the trace isn't watched.
	run := traced(test, path, false)
	for _, problem := range walk(run.graphs, run.marked, run.events) {
		test.Error(problem)
	}
	// Every program runs something; a trace without a point would pass every check here.
	walked := 0
	for _, event := range run.events {
		if _, parseError := strconv.Atoi(event); parseError == nil {
			walked++
		}
	}
	if walked == 0 {
		test.Errorf("Node ran no point at all: %q", run.events)
	}
	test.Logf("%d points walked, %d events", walked, len(run.events))
	checkGraphOracleProgram(test, path)
}

// run is one program run on Node with every point marked.
type run struct {
	graphs map[int]*Function
	marked []point
	events []string
}

// traceRuntime is what a traced program runs with, before its own code. adamicPoint records a point
// and, first, what the instruction before it in the same call did to the objects the call's tracked
// variables hold: one that holds the same object as it did at that point, which now prints
// differently, was mutated by that instruction. Printing follows every field, element and map entry,
// so a mutation of anything a variable's object reaches counts; a closure prints as itself, since
// what its cells hold isn't a tracked value. An accessor prints as itself too, never read: reading
// one runs the program's getter from inside the tracer, and a getter whose point prints the object
// that holds it would call itself until the stack ran out (getters_census_throwing_object.a). What
// a getter returns is computed, not held, and the storage it reads is the object's own fields.
// Calls are frames, and each compares only its own. A trace that isn't watched (adamicWatched,
// set by traced) records its points alone: only the ranges read what was mutated, and printing
// every object at every point is nearly all of a long trace's time on Node.
const traceRuntime = `
const adamicTrace = [];
const adamicIdentities = new WeakMap();
let adamicNextIdentity = 1;
const adamicIdentity = (value) => {
	if (!adamicIdentities.has(value)) adamicIdentities.set(value, adamicNextIdentity++);
	return adamicIdentities.get(value);
};
const adamicPrint = (value, seen) => {
	if (typeof value === 'number') return Object.is(value, -0) ? '-0' : String(value);
	if (typeof value === 'string') return JSON.stringify(value);
	if (value === null || typeof value !== 'object') return String(value);
	if (seen.has(value)) return '@' + adamicIdentity(value);
	seen.add(value);
	if (typeof value.code === 'function') return 'closure' + adamicIdentity(value);
	if (value instanceof Map) return 'map(' + [...value].map(([key, entry]) => adamicPrint(key, seen) + '=>' + adamicPrint(entry, seen)).join(',') + ')';
	if (Array.isArray(value)) return '[' + value.map((element) => adamicPrint(element, seen)).join(',') + ']';
	return '{' + Object.keys(value).map((key) => {
		const property = Object.getOwnPropertyDescriptor(value, key);
		return key + ':' + (property.get !== undefined || property.set !== undefined ? 'accessor' : adamicPrint(value[key], seen));
	}).join(',') + '}';
};
// A panic on Node is a throw a catch can take, though natively it ends the program where it stands, so
// what runs after one isn't a path of the program: the runtime silences stdout when it panics, and
// from the first point after that, the trace says so and records nothing more.
const adamicStdoutWrite = process.stdout.write;
let adamicStopped = false;
const adamicPanicked = () => {
	if (!adamicStopped && process.stdout.write !== adamicStdoutWrite) {
		adamicStopped = true;
		adamicTrace.push('panicked');
	}
	return adamicStopped;
};
let adamicNextFrame = 1;
const adamicFrames = [{ id: 0, last: -1, held: new Map() }];
const adamicEnter = (function_) => {
	if (adamicPanicked()) return;
	const frame = { id: adamicNextFrame++, last: -1, held: new Map() };
	adamicFrames.push(frame);
	adamicTrace.push('enter ' + function_);
	return frame;
};
const adamicPark = (frame) => {
 if (adamicPanicked()) return;
 if (adamicFrames.pop() !== frame) throw new Error('trace activation mismatch');
 adamicTrace.push('park ' + frame.id);
};
const adamicResume = (frame) => {
 if (adamicPanicked()) return;
 adamicFrames.push(frame);
 adamicTrace.push('resume ' + frame.id);
};
const adamicLeave = (function_) => {
	if (adamicPanicked()) return;
	adamicFrames.pop();
	adamicTrace.push('leave ' + function_);
};
const adamicMissing = () => {
	if (!adamicPanicked()) adamicTrace.push('missing');
};
const adamicPoint = (point, variables) => {
	if (adamicPanicked()) return;
	const frame = adamicFrames[adamicFrames.length - 1];
	for (const [local, read] of adamicWatched ? variables : []) {
		let value;
		try { value = read(); } catch { frame.held.delete(local); continue; }
		if (value === null || typeof value !== 'object') { frame.held.delete(local); continue; }
		const identity = adamicIdentity(value), print = adamicPrint(value, new Set());
		const before = frame.held.get(local);
		if (before !== undefined && before.identity === identity && before.print !== print && frame.last >= 0) {
			adamicTrace.push('mutated ' + local + ' ' + frame.last);
		}
		frame.held.set(local, { identity, print });
	}
	frame.last = point;
	adamicTrace.push(point);
};
`

// traceMutable reports whether a value can be mutated; strings are immutable.
func traceMutable(valueType ir.Type) bool {
	return valueType.IsReference() && valueType != ir.String
}

// traced runs a program on Node, through the JavaScript backend with every point marked, and returns
// its graphs (each in single assignment form) and the trace.
func prepareTrace(test *testing.T, path string) traceSetup {
	test.Helper()
	// node.mjs loads adamic.mjs, which re-exports json_encode.mjs and json_decode.mjs. traced runs each program in its
	// own directory, where the oracle's read_files.a and node_buffer_input.a read reading/, read_binary_files.a reads
	// reading_bytes/, and its node_fs_directory_*.a walk node_fs_directory_inputs/ and walking/.
	// Reads: go/tests/oracle/node/node.mjs
	// Reads: go/tests/oracle/node/adamic.mjs
	// Reads: go/tests/oracle/node/json_decode.mjs
	// Reads: go/tests/oracle/node/json_encode.mjs
	// Reads: go/tests/oracle/testdata/reading/*
	// Reads: go/tests/oracle/testdata/reading_bytes/*
	// Reads: go/tests/oracle/testdata/node_fs_directory_inputs/*
	// Reads: go/tests/oracle/testdata/walking/*
	runner, absolutePathError := filepath.Abs("../../tests/oracle/node/node.mjs")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program := lowered(test, path)
	result := run{graphs: map[int]*Function{}}
	points := map[*ir.Statement]map[int]point{}
	// variables is, per function, the JavaScript that reads each of its tracked variables that can
	// hold an object.
	variables := map[int]string{}
	for function := -1; function < len(program.Functions); function++ {
		graph := Build(program, function)
		Construct(graph)
		result.graphs[function] = graph
		reads := []string{}
		seen := map[DeclarationId]bool{}
		for _, identifier := range graph.Identifiers {
			local := int(identifier.Declaration) - 1
			if identifier.Declaration == 0 ||
				seen[identifier.Declaration] ||
				!traceMutable(program.Locals[local].Type) {
				continue
			}
			seen[identifier.Declaration] = true
			reads = append(reads, fmt.Sprintf("[%d, () => %s]", local, javascript.Name(program, local)))
		}
		variables[function] = "[" + strings.Join(reads, ", ") + "]"
		for _, block := range graph.Blocks {
			for _, id := range block.Instructions {
				instruction := graph.Instructions[id]
				if points[instruction.At] == nil {
					points[instruction.At] = map[int]point{}
				}
				points[instruction.At][instruction.Part] = point{function, id}
			}
		}
	}
	options := javascript.Options{
		Mark: func(at *ir.Statement, part int) string {
			found, ok := points[at][part]
			if !ok {
				return "adamicMissing()"
			}
			result.marked = append(result.marked, found)
			return fmt.Sprintf("adamicPoint(%d, %s)", len(result.marked)-1, variables[found.function])
		},
		Enter: func(function int) string {
			return fmt.Sprintf("adamicEnter(%d)", function)
		},
		Suspend: func() string { return "adamicPark(adamicActivation)" },
		Resume:  func() string { return "adamicResume(adamicActivation)" },
		Leave: func(function int) string {
			return fmt.Sprintf("adamicLeave(%d)", function)
		},
	}
	return traceSetup{run: result, body: javascript.JavaScriptWith(program, options), runner: runner}
}

type traceSetup struct {
	run
	body, runner string
}
type preparedTrace struct {
	once  sync.Once
	setup *traceSetup
}

var preparedTraces sync.Map

func tracePrepared(test *testing.T, path string) *traceSetup {
	test.Helper()
	value, _ := preparedTraces.LoadOrStore(path, &preparedTrace{})
	entry, isEntry := value.(*preparedTrace)
	if !isEntry {
		test.Fatalf("%s: the prepared trace cache holds %T", path, value)
	}
	entry.once.Do(func() { setup := prepareTrace(test, path); entry.setup = &setup })
	return entry.setup
}

// traced runs the program on Node. watched says whether each point reads its call's variables to
// report what the instruction before it mutated; the trace's points are the same either way. Only
// the mutation ranges read those reports, and the reads were about 96% of Node's time on timsort.a,
// so a check that doesn't read them asks for a trace that isn't watched. Both run the same body.
func traced(test *testing.T, path string, watched bool) run {
	test.Helper()
	setup := tracePrepared(test, path)
	result := setup.run
	directory := test.TempDir()
	trace := filepath.Join(directory, "trace.txt")
	source := fmt.Sprintf(
		"import { writeFileSync as adamicWrite } from 'node:fs';\nconst adamicWatched = %t;\n%s\nprocess.on('exit', (code) => adamicWrite(%s, [...adamicTrace, `exit ${code}`].join('\\n')));\n%s",
		watched,
		traceRuntime,
		strconv.Quote(trace),
		setup.body,
	)
	module := filepath.Join(directory, "program.mjs")
	if writeError := os.WriteFile(module, []byte(source), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	command := exec.CommandContext(
		test.Context(),
		"node",
		"--disable-warning=ExperimentalWarning",
		setup.runner,
		module,
	)
	command.Dir = filepath.Dir(path)
	teardownContext := test_deadline.Context(test)
	if stdout, stderr, captureError := child_guard.Capture(teardownContext, command); captureError != nil {
		if _, exited := captureError.(*exec.ExitError); !exited {
			test.Fatalf("node: %v\n%s%s", captureError, stdout, stderr)
		}
	}
	// A trace the teardown killed is cut short, and its events would read as the program's.
	if teardownContext.Err() != nil {
		test.Fatalf("Node trace killed at the test's teardown: %v", teardownContext.Err())
	}
	contents, readError := os.ReadFile(trace)
	if readError != nil {
		test.Fatal(readError)
	}
	result.events = strings.Split(string(contents), "\n")
	return result
}

// A trace that isn't watched runs the same points as one that is, and drops only the mutations.
// throws.a's catches take throws, and one writes into an object a call holds, so a handler's path
// and a mutation are both in what's compared.
func TestUnwatchedTraceRunsTheSamePoints(test *testing.T) {
	test.Parallel()
	path := "testdata/throws.a"
	watched, unwatched := traced(test, path, true), traced(test, path, false)
	points := slices.DeleteFunc(
		slices.Clone(watched.events),
		func(event string) bool { return strings.HasPrefix(event, "mutated ") },
	)
	if len(points) == len(watched.events) {
		test.Fatal("the watched trace reported no mutation, so the comparison drops nothing")
	}
	if !slices.Equal(points, unwatched.events) {
		test.Fatalf(
			"the unwatched trace ran other points: %d events, against the watched trace's %d without its mutations",
			len(unwatched.events),
			len(points),
		)
	}
	test.Logf("%d events, %d mutations dropped", len(points), len(watched.events)-len(points))
}

// walk follows a trace through the graphs and says everything about it that isn't a path.
func walk(graphs map[int]*Function, marked []point, events []string) []string {
	type frame struct {
		id       int
		function int
		last     *point
		// resumed is whether the call came back from a park and has run no point since.
		resumed bool
	}
	var problems []string
	var ends []string
	stack := []frame{{function: -1}}
	parked := map[int]frame{}
	end := func(current frame) {
		if problem := finishes(graphs[current.function], current.last); problem != "" {
			ends = append(ends, fmt.Sprintf("function %d: %s", current.function, problem))
		}
	}
	exit := ""
	for _, event := range events {
		top := &stack[len(stack)-1]
		switch {
		case event == "missing":
			problems = append(
				problems,
				fmt.Sprintf("function %d ran a point the graph says can't be reached", top.function),
			)
		case strings.HasPrefix(event, "enter "):
			fields := strings.Fields(event)
			function, functionError := strconv.Atoi(fields[1])
			if functionError != nil {
				problems = append(problems, fmt.Sprintf("a trace line that isn't an event: %q", event))
				continue
			}
			id := len(stack)
			if len(fields) > 2 {
				frameId, frameIdError := strconv.Atoi(fields[2])
				if frameIdError != nil {
					problems = append(problems, fmt.Sprintf("a trace line that isn't an event: %q", event))
					continue
				}
				id = frameId
			}
			stack = append(stack, frame{function: function, id: id})
		case strings.HasPrefix(event, "park "):
			id, idError := strconv.Atoi(strings.TrimPrefix(event, "park "))
			if idError != nil {
				problems = append(problems, fmt.Sprintf("a trace line that isn't an event: %q", event))
				continue
			}
			if top.last == nil {
				problems = append(problems, "park without its active invocation")
			} else {
				// An await's operand or a yield's value, the last point before its block's terminal.
				block, position := locate(graphs[top.function], top.last.instruction)
				if !Suspends(block.Terminal) || position+1 != len(block.Instructions) {
					problems = append(problems, "park bypassed a suspension terminal")
				}
			}
			parked[id] = *top
			stack = stack[:len(stack)-1]
		case strings.HasPrefix(event, "resume "):
			id, idError := strconv.Atoi(strings.TrimPrefix(event, "resume "))
			if idError != nil {
				problems = append(problems, fmt.Sprintf("a trace line that isn't an event: %q", event))
				continue
			}
			current, ok := parked[id]
			if !ok {
				problems = append(problems, "resume without a parked invocation")
			}
			delete(parked, id)
			current.resumed = true
			stack = append(stack, current)
		case strings.HasPrefix(event, "leave "):
			// A generator its consumer closed at a yield ends there: the return() an iterable view's
			// exit calls comes back in at the yield and leaves at once, running nothing of the body,
			// since a yield inside a try isn't built yet (#qk8rztp S5). The graph has no edge for it,
			// as it has none for a throw in at a yield, so only a call that ran nothing after coming
			// back is let end at one.
			closed := false
			if top.resumed && top.last != nil {
				block, _ := locate(graphs[top.function], top.last.instruction)
				_, closed = block.Terminal.(*Yield)
			}
			if !closed {
				end(*top)
			}
			stack = stack[:len(stack)-1]
		case strings.HasPrefix(event, "exit "):
			exit = strings.TrimPrefix(event, "exit ")
		case event == "panicked":
			// Nothing after a panic is a path of the program (traceRuntime); the trace records only its
			// exit from here, and a program that panicked isn't held to its calls' ends.
		case strings.HasPrefix(event, "mutated "):
			// The ranges' business (ranges_test.go), not the path's.
		default:
			index, parseError := strconv.Atoi(event)
			if parseError != nil {
				problems = append(problems, fmt.Sprintf("a trace line that isn't an event: %q", event))
				continue
			}
			next := marked[index]
			if next.function != top.function {
				problems = append(
					problems,
					fmt.Sprintf("a point of function %d ran inside a call of function %d", next.function, top.function),
				)
				continue
			}
			if problem := follows(graphs[top.function], top.last, next.instruction); problem != "" {
				problems = append(
					problems,
					fmt.Sprintf("function %d (%s): %s", top.function, graphs[top.function].Name, problem),
				)
			}
			top.last = &next
			top.resumed = false
		}
	}
	if exit == "" {
		return append(problems, "the trace has no exit: Node never finished")
	}
	// A call a panic cut short ends wherever it stood, as the program does, so only a program that
	// finished is held to ending every call where the graph returns.
	if exit == "0" {
		end(stack[0])
		problems = append(problems, ends...)
	}
	return problems
}

// follows says why next can't run right after last (nil: the call's first point), or "".
func follows(graph *Function, last *point, next InstructionId) string {
	if last != nil {
		block, position := locate(graph, last.instruction)
		if position+1 < len(block.Instructions) {
			if block.Instructions[position+1] == next {
				return ""
			}
			return fmt.Sprintf(
				"instruction %d ran after %d, which bb%d continues with %d",
				next,
				last.instruction,
				block.Id,
				block.Instructions[position+1],
			)
		}
		if reaches(graph, block, func(candidate *BasicBlock) bool { return candidate.Instructions[0] == next }) {
			return ""
		}
		return fmt.Sprintf(
			"instruction %d ran after %d, and no edge from bb%d leads there",
			next,
			last.instruction,
			block.Id,
		)
	}
	entry, _ := graph.Block(graph.Entry)
	if len(entry.Instructions) > 0 {
		if entry.Instructions[0] == next {
			return ""
		}
	} else if reaches(graph, entry, func(candidate *BasicBlock) bool { return candidate.Instructions[0] == next }) {
		return ""
	}
	return fmt.Sprintf("instruction %d ran first, and the entry doesn't lead there", next)
}

// finishes says why a call whose last point was last can't end there, or "".
func finishes(graph *Function, last *point) string {
	from, _ := graph.Block(graph.Entry)
	if last != nil {
		block, position := locate(graph, last.instruction)
		if position+1 < len(block.Instructions) {
			return fmt.Sprintf("the call ended after instruction %d, in the middle of bb%d", last.instruction, block.Id)
		}
		from = block
	}
	if leaves(from.Terminal) {
		return ""
	}
	if reaches(graph, from, nil) {
		return ""
	}
	return fmt.Sprintf("the call ended at bb%d, which doesn't lead to a return", from.Id)
}

// leaves reports whether a terminal ends the call: a return, or a throw out of the function (a call
// a throw left ends there too, its caller's catch or finally taking it).
func leaves(terminal Terminal) bool {
	switch terminal.(type) {
	case *Return, *Throw:
		return true
	case *Goto, *If, *Unreachable, *MayThrow, *Choose, *Suspend, *Yield:
		// Each goes on within the call, ends a path that never continues, or comes back to it later.
		return false
	}
	return false
}

// reaches reports whether a block's terminal leads, through blocks that run nothing, to a block
// with instructions that accept takes, or (accept nil) to a return or a throw out.
func reaches(graph *Function, from *BasicBlock, accept func(*BasicBlock) bool) bool {
	seen := map[BlockId]bool{}
	queue := []*BasicBlock{from}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		found := false
		EachSuccessor(current.Terminal, func(id BlockId) {
			if found || seen[id] {
				return
			}
			seen[id] = true
			successor, ok := graph.Block(id)
			if !ok {
				return
			}
			if len(successor.Instructions) > 0 {
				found = accept != nil && accept(successor)
				return
			}
			if leaves(successor.Terminal) && accept == nil {
				found = true
				return
			}
			queue = append(queue, successor)
		})
		if found {
			return true
		}
	}
	return false
}

// locate is the block an instruction is in, and its position there.
func locate(graph *Function, instruction InstructionId) (*BasicBlock, int) {
	for _, block := range graph.Blocks {
		for position, id := range block.Instructions {
			if id == instruction {
				return block, position
			}
		}
	}
	panic(fmt.Sprintf("flow: instruction %d is in no block", instruction))
}

// Liveness holds on every path Node takes: wherever, in a call's sequence of points, the next thing
// to touch a variable after an instruction is a read of it, the variable is live after that
// instruction. Reuse in place takes a dead value's memory, so a variable called dead that is read
// again is an object rewritten under a reader.
func checkLivenessProgram(test *testing.T, path string) {
	test.Helper()
	// Neither liveness nor the definitions read what was mutated, so the trace isn't watched.
	run := traced(test, path, false)
	live := map[int]map[InstructionId]map[DeclarationId]bool{}
	for function, graph := range run.graphs {
		live[function] = LiveOut(graph)
	}
	count := 0
	for _, sequence := range frames(test, run) {
		graph := run.graphs[sequence.function]
		throwers := throwingInstructions(graph)
		// Backward: readNext says whether the next thing to touch a variable is a read.
		readNext := map[DeclarationId]bool{}
		for position := len(sequence.points) - 1; position >= 0; position-- {
			id := sequence.points[position]
			for variable, read := range readNext {
				count++
				if read && !live[sequence.function][id][variable] {
					test.Errorf(
						"function %d (%s): a variable (declaration %d) is read after instruction %d, where liveness says it's dead",
						sequence.function,
						graph.Name,
						variable,
						id,
					)
				}
			}
			instruction := graph.Instructions[id]
			if !threw(graph, throwers, sequence.points, position) {
				for _, define := range instruction.Defines {
					readNext[graph.Identifiers[define.Identifier].Declaration] = false
				}
			}
			for _, use := range instruction.Uses {
				readNext[graph.Identifiers[use.Identifier].Declaration] = true
			}
		}
	}
	if path == "testdata/joins.a" && count == 0 {
		test.Error("nothing was checked in the witness program")
	}
	test.Logf("%d variable-and-point pairs checked", count)
	// The same run, read forward: which definition each use read on Node. It rides on liveness's
	// trace rather than a family of its own, since both ask what a throw left behind.
	checkDefinitionsRan(test, path, run)
}

// Every use names the definition Node ran: following a call's points forward, the definitions of a
// variable that took effect last (an instruction that threw made none, threw says when) are among
// the sites the use's value comes to, through any phis. A catch that reads a variable a throwing
// call never assigned reads its old value on Node, and single assignment has to name that one.
// Reaching definitions (flow_test.go) is computed over the same graph; this holds it to the run.
func checkDefinitionsRan(test *testing.T, path string, run run) {
	test.Helper()
	count := 0
	for _, sequence := range frames(test, run) {
		graph := run.graphs[sequence.function]
		throwers := throwingInstructions(graph)
		named := definitionSites(graph)
		declaration := func(place Place) DeclarationId { return graph.Identifiers[place.Identifier].Declaration }
		// ran is, per variable, the definitions that may have run last: one, unless an instruction
		// that may throw was followed by a point both its ways lead to, and then either.
		ran := map[DeclarationId][]site{}
		for index, parameter := range graph.Parameters {
			ran[declaration(parameter)] = []site{{-1, index}}
		}
		for position, id := range sequence.points {
			instruction := graph.Instructions[id]
			for _, use := range instruction.Uses {
				last, ok := ran[declaration(use)]
				if !ok {
					test.Errorf(
						"function %d (%s): instruction %d reads %s before any definition of it ran",
						sequence.function,
						graph.Name,
						id,
						graph.PlaceString(use),
					)
					continue
				}
				count++
				sites := named.of(use.Identifier)
				for _, each := range last {
					if !slices.Contains(sites, each) {
						test.Errorf(
							"function %d (%s): %s in instruction %d names %v, but the definition that ran is %v",
							sequence.function,
							graph.Name,
							graph.PlaceString(use),
							id,
							sites,
							each,
						)
					}
				}
			}
			if len(instruction.Defines) == 0 {
				continue
			}
			made := !threw(graph, throwers, sequence.points, position)
			either := false
			if throws, ok := throwers[id]; ok && !made && position+1 < len(sequence.points) {
				next := sequence.points[position+1]
				either = leadsTo(graph, throws.Next, next) && leadsTo(graph, throws.Handler, next)
			}
			for index, define := range instruction.Defines {
				variable := declaration(define)
				switch {
				case made:
					ran[variable] = []site{{int(id), index}}
				case either:
					ran[variable] = append(slices.Clone(ran[variable]), site{int(id), index})
				}
			}
		}
	}
	if (path == "../../tests/oracle/testdata/throw_keeps_old_value.a" || path == "testdata/throws.a") && count == 0 {
		test.Error("no use was checked in the witness program")
	}
	test.Logf("%d uses held to the definition that ran", count)
}

// throwingInstructions is, for each instruction that ends a block by maybe throwing, its terminal.
func throwingInstructions(graph *Function) map[InstructionId]*MayThrow {
	throwers := map[InstructionId]*MayThrow{}
	for _, block := range graph.Blocks {
		if throws, ok := block.Terminal.(*MayThrow); ok && len(block.Instructions) > 0 {
			throwers[block.Instructions[len(block.Instructions)-1]] = throws
		}
	}
	return throwers
}

// threw reports whether the point at position, when it can throw, may have on this run: the point
// after it is one its handler leads to, or one its next doesn't, or there is none (the call left by
// a throw). A throw never gives the instruction's variables their values. When both ways lead to the
// same point, either may have happened, and liveness must hold for the throw too.
func threw(graph *Function, throwers map[InstructionId]*MayThrow, points []InstructionId, position int) bool {
	throws, ok := throwers[points[position]]
	if !ok {
		return false
	}
	if position+1 == len(points) {
		return true
	}
	next := points[position+1]
	return leadsTo(graph, throws.Handler, next) || !leadsTo(graph, throws.Next, next)
}

// leadsTo reports whether control entering a block runs next first: the block's own first
// instruction, or, through blocks that run nothing, the first of a block after it.
func leadsTo(graph *Function, id BlockId, next InstructionId) bool {
	block, ok := graph.Block(id)
	if !ok {
		return false
	}
	if len(block.Instructions) > 0 {
		return block.Instructions[0] == next
	}
	return reaches(graph, block, func(candidate *BasicBlock) bool { return candidate.Instructions[0] == next })
}

// sequence is one call's points, in the order they ran.
type sequence struct {
	function int
	points   []InstructionId
}

// frames splits a trace into its calls' sequences. A call still parked when the program ends (an
// await that never settled, a generator its consumer dropped part way) is a sequence too: its points
// ran, and its last is a suspension's, which can't throw, so it reads as it would have resumed. A
// call or frame number that doesn't parse fails the test, since every frame after it would be misread.
func frames(test *testing.T, run run) []sequence {
	test.Helper()
	var done []sequence
	stack := []sequence{{function: -1}}
	parked := map[int]sequence{}
	for _, event := range run.events {
		switch {
		case strings.HasPrefix(event, "enter "):
			function, functionError := strconv.Atoi(strings.TrimPrefix(event, "enter "))
			if functionError != nil {
				test.Fatalf("a trace line that isn't an event: %q: %v", event, functionError)
			}
			stack = append(stack, sequence{function: function})
		case strings.HasPrefix(event, "park "):
			id, idError := strconv.Atoi(strings.TrimPrefix(event, "park "))
			if idError != nil {
				test.Fatalf("a trace line that isn't an event: %q: %v", event, idError)
			}
			parked[id] = stack[len(stack)-1]
			stack = stack[:len(stack)-1]
		case strings.HasPrefix(event, "resume "):
			id, idError := strconv.Atoi(strings.TrimPrefix(event, "resume "))
			if idError != nil {
				test.Fatalf("a trace line that isn't an event: %q: %v", event, idError)
			}
			stack = append(stack, parked[id])
			delete(parked, id)
		case strings.HasPrefix(event, "leave "):
			done = append(done, stack[len(stack)-1])
			stack = stack[:len(stack)-1]
		default:
			if index, parseError := strconv.Atoi(event); parseError == nil {
				top := &stack[len(stack)-1]
				top.points = append(top.points, run.marked[index].instruction)
			}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(parked)) {
		done = append(done, parked[id])
	}
	return append(done, stack...)
}

// Hold suspension edges to executed Node paths, independently of static single assignment construction.
func TestAsyncTraceRejectsWrongSuspensionEdge(test *testing.T) {
	test.Parallel()
	run := traced(test, "../../tests/oracle/testdata/async_three.a", false)
	if problems := walk(run.graphs, run.marked, run.events); len(problems) != 0 {
		test.Fatalf("control graph rejects Node: %v", problems)
	}
	// traced shares immutable setup with the per-program flow units. Mutate a
	// fresh graph, not the cached control other parallel tests are walking.
	graphs := map[int]*Function{}
	for function := range run.graphs {
		graph := Build(lowered(test, "../../tests/oracle/testdata/async_three.a"), function)
		Construct(graph)
		graphs[function] = graph
	}
	changed := 0
	for _, graph := range graphs {
		for _, block := range graph.Blocks {
			if terminal, ok := block.Terminal.(*Suspend); ok {
				terminal.Fulfilled = terminal.Rejected
				changed++
			}
		}
	}
	if changed == 0 || len(walk(graphs, run.marked, run.events)) == 0 {
		test.Fatal("wrong suspension edge survived Node path check")
	}
}
