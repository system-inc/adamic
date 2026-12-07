package oracle

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	goruntime "runtime"
	"strconv"
	"testing"

	"github.com/system-inc/adamic/compiler/ir"
	"github.com/system-inc/adamic/compiler/native"
	"github.com/system-inc/adamic/compiler/native_runtime"
)

// heap.c gives a thread's spare chunks back only at a quiet point (#vea9pph, Adamic's ruling): a wait
// that would block at least ADAMIC_HEAP_QUIET_MS first waits that long, and if it ends with nothing
// to do, the spares past the cap go back and the wait goes on to its own deadline. These run whole
// programs through both quiet points, the event loop's wait and a pool worker's park, unsanitized,
// since under AddressSanitizer every value is malloc's and there are no chunks to give back.
//   - "burst then wait": a million values held at module level, dropped, then one 300 ms timer.
//     Read in the timer's callback, the process holds far less than when they were dropped, and the
//     counted build says chunks went back. Keeping every spare reads the two the same.
//   - "fast timer churn": a 1 ms timer churns values every tick, so no wait ever reaches the quiet
//     span, and nothing goes back (Adamic's condition 2).
//   - "deadline": a 100 ms timer armed after a burst fires as late as the same timer with no burst,
//     within 5 ms, since the wait's remainder runs to the loop's own deadline. That bound is a wall
//     clock, so it's held only on the reference box (ADAMIC_UNIT_BUDGET=1) and logged elsewhere.
//   - "parked workers": parallelMap's workers build and drop values, park, and give theirs back while
//     the main thread spins, so no quiet point of the main thread's can be what gave them back.
//
// Mutants, each red here: no quiet span in host_default_wait (burst then wait); the remainder waited
// as the full timeout again after the span (deadline, 10 ms late); a release as a chunk empties, at
// the drop (fast timer churn releases); park waiting without its span (parked workers).
const heapQuietResident = `import { readFileSync } from 'node:fs';

// resident is VmRSS from /proc/self/status, or -1 where there's none.
function resident(): number {
	try {
		const status = readFileSync('/proc/self/status', 'utf8');
		for (const line of status.split('\n')) {
			if (line.startsWith('VmRSS:')) {
				const value = line.slice(6).trim();
				const space = value.indexOf(' ');
				return Number(space < 0 ? value : value.slice(0, space));
			}
		}
	} catch (error) {
		return -1;
	}
	return -1;
}
`

const heapQuietBurst = `interface Item {
	readonly value: number;
	readonly label: string;
}
let held: Item[] = [];
for (let index = 0; index < 1000000; index += 1) {
	held.push({ value: index, label: ` + "`k${index % 997}`" + ` });
}
let total = 0;
for (const item of held) {
	total = (total + item.value + item.label.length) % 1000003;
}
held = [];
`

var heapQuietSources = map[string]string{
	"burst then wait": heapQuietResident + heapQuietBurst + `const dropped = resident();
setTimeout(() => {
	const idle = resident();
	console.error(` + "`rss dropped ${dropped} idle ${idle}`" + `);
	console.log(` + "`total ${total}`" + `);
}, 300);
`,
	"fast timer churn": `import 'node:timers';
interface Item {
	readonly value: number;
	readonly label: string;
}
let held: Item[] = [];
let ticks = 0;
let total = 0;
function tick(): void {
	held = [];
	for (let index = 0; index < 50000; index += 1) {
		held.push({ value: index, label: ` + "`t${index % 97}`" + ` });
	}
	total = (total + held.length) % 1000003;
	ticks += 1;
	if (ticks < 100) {
		setTimeout(tick, 1);
	} else {
		held = [];
		console.log(` + "`ticks ${ticks} total ${total}`" + `);
	}
}
setTimeout(tick, 1);
`,
	"deadline": `import { performance } from 'node:perf_hooks';
` + heapQuietBurst + `const start = performance.now();
setTimeout(() => {
	console.error(` + "`delay ${Math.round(performance.now() - start)}`" + `);
	console.log(` + "`fired ${total}`" + `);
}, 100);
`,
	"deadline control": `import { performance } from 'node:perf_hooks';
const start = performance.now();
setTimeout(() => {
	console.error(` + "`delay ${Math.round(performance.now() - start)}`" + `);
	console.log('fired');
}, 100);
`,
}

const heapQuietWorkers = `import { performance } from 'node:perf_hooks';
import { parallelMap } from 'adamic';
interface Item {
	readonly value: number;
	readonly label: string;
}
function build(seed: number): number {
	const made: Item[] = [];
	for (let index = 0; index < 300000; index += 1) {
		made.push({ value: index + seed, label: ` + "`w${index % 89}`" + ` });
	}
	let total = 0;
	for (const item of made) {
		total = (total + item.value + item.label.length) % 1000003;
	}
	return total;
}
const seeds: readonly number[] = [0, 1, 2, 3, 4, 5, 6, 7];
const totals = parallelMap(seeds, build);
let sum = 0;
for (const each of totals) {
	sum = (sum + each) % 1000003;
}
// The main thread spins rather than waits, so it never reaches a quiet point of its own: only the
// parked workers can give their chunks back meanwhile.
const start = performance.now();
let spins = 0;
while (performance.now() - start < 300) {
	spins += 1;
}
console.log(` + "`sum ${sum} spun ${spins > 0}`" + `);
`

func TestHeapQuietPoints(test *testing.T) {
	test.Parallel()
	if goruntime.GOOS != "linux" {
		test.Skip("reads /proc/self/status, and the release is pinned on Linux")
	}
	build := func(test *testing.T, name, extension, source string) (*ir.Program, string) {
		test.Helper()
		path := filepath.Join(test.TempDir(), "main"+extension)
		if writeError := os.WriteFile(path, []byte(source), 0o600); writeError != nil {
			test.Fatal(writeError)
		}
		program, loweredError := lowered(test, path)
		if loweredError != nil {
			test.Fatalf("%s: %v", name, loweredError)
		}
		return program, path
	}
	binary := func(test *testing.T, program *ir.Program, count bool) string {
		test.Helper()
		output := filepath.Join(test.TempDir(), "native")
		if buildError := native.Build(
			native.C(program),
			output,
			native_runtime.Options{Count: count},
		); buildError != nil {
			test.Fatal(buildError)
		}
		return output
	}
	// The programs write their own measurements to stderr, which differ from Node's, so they agree with
	// Node by their output and exit code.
	agrees := func(test *testing.T, path string, got run) {
		test.Helper()
		if truth := onNode(test, path); truth.exitCode != got.exitCode || !bytes.Equal(truth.stdout, got.stdout) {
			test.Fatalf(
				"native: exit %d, stdout %q; Node: exit %d, stdout %q; stderr %q",
				got.exitCode,
				got.stdout,
				truth.exitCode,
				truth.stdout,
				got.stderr,
			)
		}
	}
	released := func(test *testing.T, stderr []byte) int {
		test.Helper()
		match := regexp.MustCompile(`adamic: heap counts: released (\d+)`).FindSubmatch(stderr)
		if match == nil {
			return 0
		}
		value, parseError := strconv.Atoi(string(match[1]))
		if parseError != nil {
			test.Fatal(parseError)
		}
		return value
	}
	number := func(test *testing.T, pattern string, text []byte) int {
		test.Helper()
		match := regexp.MustCompile(pattern).FindSubmatch(text)
		if match == nil {
			test.Fatalf("no %q in %q", pattern, text)
		}
		value, parseError := strconv.Atoi(string(match[1]))
		if parseError != nil {
			test.Fatal(parseError)
		}
		return value
	}
	test.Run("burst then wait", func(test *testing.T) {
		test.Parallel()
		program, path := build(test, "burst then wait", ".ts", heapQuietSources["burst then wait"])
		plain := execute(test, binary(test, program, false))
		agrees(test, path, plain)
		dropped, idle := number(test, `rss dropped (\d+)`, plain.stderr), number(test, `idle (\d+)`, plain.stderr)
		if idle*2 > dropped {
			test.Errorf(
				"read in the timer's callback the process holds %d KB, against %d KB when the values were dropped: the wait gave nothing back",
				idle,
				dropped,
			)
		}
		if counted := execute(test, binary(test, program, true)); released(test, counted.stderr) == 0 {
			test.Errorf("the counted build released no chunks: %s", counted.stderr)
		}
		test.Logf("dropped %d KB, idle %d KB", dropped, idle)
	})
	test.Run("fast timer churn", func(test *testing.T) {
		test.Parallel()
		program, path := build(test, "fast timer churn", ".ts", heapQuietSources["fast timer churn"])
		counted := execute(test, binary(test, program, true))
		agrees(test, path, counted)
		if count := released(test, counted.stderr); count != 0 {
			test.Errorf(
				"a loop ticking every millisecond gave back %d chunks, want none: no wait of its reaches the quiet span",
				count,
			)
		}
	})
	test.Run("deadline", func(test *testing.T) {
		test.Parallel()
		burst, burstPath := build(test, "deadline", ".ts", heapQuietSources["deadline"])
		control, controlPath := build(test, "deadline control", ".ts", heapQuietSources["deadline control"])
		burstBinary, controlBinary := binary(test, burst, false), binary(test, control, false)
		least := func(path, name string) int {
			best := -1
			for range 3 {
				got := execute(test, name)
				agrees(test, path, got)
				if delay := number(test, `delay (\d+)`, got.stderr); best < 0 || delay < best {
					best = delay
				}
			}
			return best
		}
		after, alone := least(burstPath, burstBinary), least(controlPath, controlBinary)
		// A wall clock read under load: held to its 5 ms on the reference box, which sets
		// ADAMIC_UNIT_BUDGET=1, and only logged elsewhere, where a loaded machine ran 124 and 127 ms
		// against 100 at heads touching nothing of the runtime (#y3rsavj). Its mutant runs 10 ms late,
		// inside a loaded box's noise, so the budget box is the only place the row can say anything.
		if after > alone+5 {
			if os.Getenv("ADAMIC_UNIT_BUDGET") == "1" {
				test.Errorf(
					"a 100 ms timer armed after a burst fired after %d ms, against %d ms with no burst: the wait after the quiet span overran the loop's deadline",
					after,
					alone,
				)
			} else {
				test.Logf(
					"a 100 ms timer armed after a burst fired after %d ms, against %d ms with no burst, over the 5 ms held on the reference box",
					after,
					alone,
				)
			}
		}
		test.Logf("after a burst %d ms, alone %d ms", after, alone)
	})
	test.Run("parked workers", func(test *testing.T) {
		test.Parallel()
		if goruntime.NumCPU() < 2 {
			test.Skip("with one processor the main thread runs every range, and no worker holds anything to give back")
		}
		program, path := build(test, "parked workers", ".a", heapQuietWorkers)
		counted := execute(test, binary(test, program, true))
		agrees(test, path, counted)
		if released(test, counted.stderr) == 0 {
			test.Errorf("parked workers gave back no chunks: %s", counted.stderr)
		}
	})
}
