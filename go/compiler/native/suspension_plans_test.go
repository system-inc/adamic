package native

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// The three ownership plans run on every program, and only a suspending function's body is left out
// of them (#kha2ea0): one setTimeout or Promise used to empty them for the whole program, so graph.ts
// with its timer read 0 regions and 1.9 times Node's user time, where its twin without the timer read
// 10,485,750 regions and 0.83 times.

// suspensionProgram lowers source as main.a.
func suspensionProgram(test *testing.T, source string) *ir.Program {
	test.Helper()
	return suspensionProgramAs(test, source, "main.a")
}

// suspensionProgramAs lowers source as the file named.
func suspensionProgramAs(test *testing.T, source, name string) *ir.Program {
	test.Helper()
	path := filepath.Join(test.TempDir(), name)
	if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	loaded, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	program, lowerError := lower.Lower(context.Background(), loaded)
	if lowerError != nil {
		test.Fatal(lowerError)
	}
	return program
}

// suspensionRun builds program sanitized and runs it, failing unless it prints want and exits 0
// with nothing on stderr: ASan's report of a read of a freed region is that stderr.
func suspensionRun(test *testing.T, program *ir.Program, want string) {
	test.Helper()
	binary := filepath.Join(test.TempDir(), "native")
	if buildError := Build(C(program), binary, native_runtime.Options{Sanitize: true}); buildError != nil {
		test.Fatal(buildError)
	}
	command := exec.Command(binary)
	command.Env = append(os.Environ(), "ASAN_OPTIONS=detect_leaks=1:halt_on_error=1", "UBSAN_OPTIONS=halt_on_error=1")
	var out bytes.Buffer
	var errs bytes.Buffer
	command.Stdout, command.Stderr = &out, &errs
	runError := command.Run()
	if runError != nil || out.String() != want || errs.Len() != 0 {
		test.Fatalf(
			"native: %v, stdout %q, stderr %q; want exit 0 and %q, as Node prints",
			runError,
			out.String(),
			errs.String(),
			want,
		)
	}
}

// statementsOf is every statement in body, nested ones too, by the address the plans key them by.
func statementsOf(body []ir.Statement) map[*ir.Statement]bool {
	set := map[*ir.Statement]bool{}
	var visit func([]ir.Statement)
	visit = func(list []ir.Statement) {
		for index := range list {
			set[&list[index]] = true
			walkStatement(list[index], func(ir.Expression) {
				// Only a statement is keyed here, so an expression on the way adds nothing to the set.
			}, visit)
		}
	}
	visit(body)
	return set
}

func functionNamed(test *testing.T, program *ir.Program, name string) int {
	test.Helper()
	for index, function := range program.Functions {
		if function.Name == name {
			return index
		}
	}
	test.Fatalf("no function %s", name)
	return -1
}

// A region made in a statement and handed to a suspending function's parameter would end with the
// statement, while the function reads it after it resumes (Memory's rule 1). countLater reads p after
// its await, and relay hands its own p on to countLater, so its p escapes only through the fixed
// point. weigh doesn't suspend, and measure's statement handing it make(5) keeps its region in a program
// that holds promises. The top-level awaits make Main a suspending module function, so the controls
// live in functions that don't suspend. Mutant: the Suspends() clause dropped from the escape seed, and countLater's
// and relay's p flow nowhere, start's and startRelay's statements take regions, and ASan reports the read.
func TestSuspendingCalleeParametersEscape(test *testing.T) {
	test.Parallel()
	program := suspensionProgram(test, `interface P {
    readonly x: number;
}
function make(n: number): P {
    return { x: n };
}
// Each field is read into arithmetic held in a local, as graph.ts's sum reads its node: a field
// returned or handed on alone counts as the parameter escaping today (region.go's escaping, #1jch5ez),
// which would hide the region this pins.
function weigh(p: P): number {
    const weight = 1 + p.x;
    return weight;
}
async function countLater(p: P): Promise<number> {
    await Promise.resolve(0);
    const seen = 1 + p.x;
    console.log("later " + String(seen));
    return seen;
}
function relay(p: P): Promise<number> {
    return countLater(p);
}
function start(): Promise<number> {
    const pending = countLater(make(7));
    return pending;
}
function startRelay(): Promise<number> {
    const pending = relay(make(9));
    return pending;
}
function measure(): number {
    let weight = 0;
    weight += weigh(make(5));
    return weight;
}
console.log("sync " + String(measure()));
await start();
await startRelay();
`)
	plan := planRegions(program)
	for _, name := range []string{"countLater", "relay"} {
		if !plan.escapes[functionNamed(test, program, name)][0] {
			test.Errorf("%s's p flows nowhere, though a suspending body reads it after the call returns", name)
		}
	}
	for _, name := range []string{"start", "startRelay"} {
		for statement := range statementsOf(program.Functions[functionNamed(test, program, name)].Body) {
			if plan.statements[statement] {
				test.Errorf("%s's statement takes a region handed to a suspending parameter", name)
			}
		}
	}
	measured := statementsOf(program.Functions[functionNamed(test, program, "measure")].Body)
	regions := 0
	for statement := range plan.statements {
		if measured[statement] {
			regions++
		}
	}
	if regions == 0 {
		test.Error("measure's weigh(make(5)) took no region in a program holding promises")
	}
	suspensionRun(test, program, "sync 6\nlater 8\nlater 10\n")
}

// A suspending body keeps its locals in frame cells, which reuse's entries and a borrowed element's
// binding don't name, so the plans leave its body out (#kha2ea0): work, an async function, and steps,
// a generator, each hold a statement that would take a region, a spread that would be reused and an
// element that would be borrowed. grow and summary don't suspend and keep theirs: a spread reused in
// grow, and a region in summary (its own maker, since make's literals also go into the global boxes,
// which keeps them out of a region), which also consumes the generator, since a consumer can't sit in the
// suspending module function the top-level await makes Main. Mutant: the Suspends() skips dropped from planRegions'
// statements, planReuse and planElementBorrows, and the plans reach into work and steps.
func TestSuspendingBodiesPlanNothing(test *testing.T) {
	test.Parallel()
	program := suspensionProgram(test, `interface Box {
    readonly n: number;
    readonly tag: string;
}
function make(n: number): Box {
    return { n: n, tag: "t" + String(n) };
}
function weigh(b: Box): number {
    return b.n;
}
interface P {
    readonly x: number;
}
function makeP(n: number): P {
    return { x: n };
}
function weighP(p: P): number {
    const weight = 1 + p.x;
    return weight;
}
function grow(b: Box): Box {
    let c = { ...b, n: b.n + 1 };
    c = { ...c, n: c.n + 1 };
    return c;
}
async function work(xs: Box[]): Promise<number> {
    let total = 0;
    total += weigh(make(1));
    let b = make(2);
    await Promise.resolve(0);
    b = { ...b, n: b.n + 10 };
    for (const x of xs) {
        total += x.n;
    }
    const first = xs[0];
    await Promise.resolve(0);
    total += b.n + (first === undefined ? 0 : first.n);
    return total;
}
function* steps(xs: Box[]) {
    let b = make(3);
    yield 0;
    b = { ...b, n: b.n + 1 };
    for (const x of xs) {
        yield x.n + b.n;
    }
}
async function report(xs: Box[]): Promise<void> {
    const total = await work(xs);
    console.log("total " + String(total));
}
const boxes: Box[] = [make(4), make(5)];
function summary(): string {
    let seen = 0;
    for (const v of steps(boxes)) {
        seen += v;
    }
    let weight = 0;
    weight += weighP(makeP(6));
    return "seen " + String(seen) + " grown " + String(grow(make(1)).n) + " weight " + String(weight);
}
console.log(summary());
await report(boxes);
`)
	borrows, lending := planElementBorrows(program)
	reuse := planReuse(program, lending)
	regions := planRegions(program)
	for _, name := range []string{"work", "steps", "report"} {
		index := functionNamed(test, program, name)
		if !program.Functions[index].Suspends() {
			test.Fatalf("%s doesn't suspend", name)
		}
		for statement := range statementsOf(program.Functions[index].Body) {
			if regions.statements[statement] ||
				borrows[statement] ||
				reuse.spreads[statement] != nil ||
				reuse.arrays[statement] != nil ||
				reuse.moves[statement] != nil {
				test.Errorf("a plan reaches into %s's body", name)
			}
		}
	}
	grown := statementsOf(program.Functions[functionNamed(test, program, "grow")].Body)
	reused := false
	for statement := range reuse.spreads {
		reused = reused || grown[statement]
	}
	if !reused {
		test.Error("grow's spread isn't reused in a program holding promises and a generator")
	}
	summarized := statementsOf(program.Functions[functionNamed(test, program, "summary")].Body)
	region := false
	for statement := range regions.statements {
		region = region || summarized[statement]
	}
	if !region {
		test.Error("summary's weighP(makeP(6)) took no region in a program holding promises and a generator")
	}
	suspensionRun(test, program, "seen 17 grown 3 weight 7\ntotal 26\n")
}

// Runtime Performance's graph.ts (#ahnc64w), made small: a graph built fresh and summed in one
// statement, ten rounds of it in the original, and one trailing setTimeout. The timer used to cost the
// program every region; graph's statement now takes its region, and the emitted C opens and ends one.
// Mutant: the program-wide gate put back in cProgram, and the C holds no region.
func TestTimerProgramKeepsItsRegions(test *testing.T) {
	test.Parallel()
	program := suspensionProgramAs(test, `import 'node:timers';
interface Node {
	readonly value: number;
	readonly next: Node | undefined;
	readonly back: Node | undefined;
}
function build(depth: number, value: number): Node {
	if (depth === 0) {
		return { value, next: undefined, back: undefined };
	}
	return { value, next: build(depth - 1, value + 1), back: build(depth - 1, value + 2) };
}
function sum(node: Node): number {
	let total = 1 + node.value;
	if (node.next !== undefined) {
		total += sum(node.next);
	}
	if (node.back !== undefined) {
		total += sum(node.back);
	}
	return total;
}
function graph(seed: number): number {
	const total = sum(build(3, seed));
	return total;
}
let checksum = 0;
for (let round = 0; round < 3; round += 1) {
	checksum += graph(round);
}
console.log(`+"`graph checksum ${checksum}`"+`);
setTimeout(() => {
	console.log('quiet');
}, 1);
`, "main.ts")
	if !program.HasPromises() {
		test.Fatal("the timer no longer makes HasPromises true, so this pin no longer holds the gate")
	}
	graph := statementsOf(program.Functions[functionNamed(test, program, "graph")].Body)
	planned := false
	for statement := range planRegions(program).statements {
		planned = planned || graph[statement]
	}
	if !planned {
		test.Error("graph's statement took no region in a program holding a timer")
	}
	if !strings.Contains(C(program), "adamic_region_end(") {
		test.Error("the emitted C ends no region in a program holding a timer")
	}
	suspensionRun(test, program, "graph checksum 243\nquiet\n")
}

// A fresh function emitted just before an async one: emitting the fresh one's region version left the
// emitter in it, and the async function after it was named and signed as a region version, so nothing
// defined the one its callers call (async_methods.a's split link, where Worker.allocate precedes
// Worker.work). Every program that holds promises could reach it once the plans run there.
// Mutant: cProgram's reset before a suspending function dropped, and clang finds later never defined.
func TestAsyncAfterAFreshFunction(test *testing.T) {
	test.Parallel()
	program := suspensionProgram(test, `interface P {
    readonly x: number;
}
function make(n: number): P {
    return { x: n };
}
async function later(n: number): Promise<number> {
    await Promise.resolve(0);
    return n + 1;
}
function weigh(p: P): number {
    const weight = 1 + p.x;
    return weight;
}
function measure(): number {
    let weight = 0;
    weight += weigh(make(2));
    return weight;
}
console.log(String(measure()));
console.log(String(await later(1)));
`)
	if !planRegions(program).fresh[functionNamed(test, program, "make")] {
		test.Fatal("make isn't fresh, so this pin no longer puts a region version before an async function")
	}
	if make, later := functionNamed(test, program, "make"), functionNamed(test, program, "later"); later != make+1 {
		test.Fatalf(
			"later (%d) doesn't follow make (%d), so this pin no longer emits it right after a region version",
			later,
			make,
		)
	}
	suspensionRun(test, program, "3\n2\n")
}

// A fresh function's region version can't hand one of its allocations to a suspending callee today
// (Memory's road on #kha2ea0): the call's promise would have to be awaited where it's made, and a fresh
// function returns an object literal, so it can neither await nor return it. Lowering stops it there,
// before any plan. If this road ever lowers, the pin goes red, and the fresh function's escape has to be
// pinned under ASan with the Suspends() seed dropped as its mutant.
func TestFreshFunctionCannotHandItsAllocationToASuspendingCallee(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "main.a")
	if writeError := os.WriteFile(path, []byte(`interface P {
    readonly x: number;
}
interface Box {
    readonly y: number;
}
function make(n: number): P {
    return { x: n };
}
async function countLater(p: P): Promise<number> {
    await Promise.resolve(0);
    const seen = 1 + p.x;
    return seen;
}
function holder(n: number): Box {
    const pending = countLater(make(n));
    return { y: n };
}
function weighBox(b: Box): number {
    const weight = 1 + b.y;
    return weight;
}
console.log(String(weighBox(holder(4))));
`), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	loaded, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	_, lowerError := lower.Lower(context.Background(), loaded)
	if lowerError == nil || !strings.Contains(lowerError.Error(), "a promise not awaited in the same function") {
		test.Fatalf("want lowering's stop for a promise holder neither awaits nor returns, got %v", lowerError)
	}
}
