package lower

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// recordSlotOptions is tsc's CompilerOptions in small: typed members beside an index signature whose
// values are a union, so every member is stored boxed in one Union slot, and string[], (string | number)[]
// and MapLike<string[]> share it with the scalars (#y852c3c).
const recordSlotOptions = `interface MapLike<T> { [index: string]: T; }
interface Options {
    target?: number;
    strict?: boolean;
    lib: string[];
    rootDirs?: string[];
    types?: string[];
    suffixes?: (string | number)[];
    paths?: MapLike<string[]>;
    [option: string]: string | number | boolean | string[] | (string | number)[] | MapLike<string[]> | undefined;
}
const opts: Options = { target: 9, lib: ["es2020", "dom"], rootDirs: ["src", "test"], suffixes: [".ios", 2] };
`

// recordSlotView is whether a program carries the slot read's view: an origin, and V3's array contract
// for it, readonly whatever the member's declared type (recordReadSlotView's condition, Runtime's 1).
func recordSlotView(program *ir.Program, viewed string) bool {
	if len(program.ViewOrigins) == 0 {
		return false
	}
	for _, contract := range program.ViewContracts {
		if contract.Kind == ir.ViewArray && contract.Name == viewed && contract.ArrayReadonly && contract.Element != 0 {
			return true
		}
	}
	return false
}

// checkedHandouts is the ViewType of every for-of handout a lowered program keeps an element check on.
func checkedHandouts(program *ir.Program) []string {
	var found []string
	inspect := func(node any) bool {
		if loop, ok := node.(ir.ForOf); ok &&
			loop.ElementCheck != nil &&
			loop.ElementCheck.Contract != 0 &&
			!loop.ElementCheck.Unrelated {
			found = append(found, loop.ElementCheck.ViewType)
		}
		return true
	}
	walk(program.Main, inspect)
	for _, function := range program.Functions {
		walk(function.Body, inspect)
	}
	return found
}

// checkedElementRead is whether a lowered program keeps view's element read checked: a ViewElement with
// a contract, never put back as a raw ArrayIndex.
func checkedElementRead(program *ir.Program, view string) bool {
	found := false
	inspect := func(node any) bool {
		if read, ok := node.(ir.ViewElement); ok && read.View == view && read.Contract != 0 && !read.Unrelated {
			found = true
		}
		return !found
	}
	walk(program.Main, inspect)
	for _, function := range program.Functions {
		walk(function.Body, inspect)
	}
	return found
}

// tsc's shape (moduleNameResolver.ts reads o.rootDirs and o.typeRoots so): the member read out of the Union
// slot lowers, no longer NotYet, as a view origin whose elements are each checked as the loop hands them
// out. A (string | number)[] member is read the same way, its element held to string | number.
func TestRecordSlotArrayReadIsACheckedView(test *testing.T) {
	test.Parallel()
	for _, row := range []struct{ name, member, element, viewed string }{
		{"string[]", "rootDirs", "string", "readonly string[]"},
		{"(string | number)[]", "suffixes", "string | number", "readonly (string | number)[]"},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			program, lowerSourceAsError := lowerSourceAs(
				test,
				recordSlotOptions+`function each(options: Options): void {
    const dirs = options.`+row.member+`;
    if (dirs) {
        for (const d of dirs) {
            console.log(String(d));
        }
    }
}
each(opts);
`,
				".ts",
			)
			if lowerSourceAsError != nil {
				test.Fatalf("the slot read stopped: %v", lowerSourceAsError)
			}
			if !recordSlotView(program, row.viewed) {
				test.Fatalf(
					"no view origin with a readonly %s contract: %d origins, contracts %#v",
					row.viewed,
					len(program.ViewOrigins),
					program.ViewContracts,
				)
			}
			if handouts := checkedHandouts(program); len(handouts) != 1 || handouts[0] != row.element {
				test.Fatalf("the loop's handout isn't checked as %s: %v", row.element, handouts)
			}
		})
	}
	// A number[] beside no other array member was stopped all the same, the TestNamedRecordRefusals row it
	// was, since the representation alone sent every array to the stop. It's a view origin now, in .a and .ts.
	for _, extension := range []string{".a", ".ts"} {
		program, lowerSourceAsError := lowerSourceAs(
			test,
			`interface R {named?:number[];[key:string]:number[]|string|undefined} function read(r:R):number|undefined {return r.named?.length;}`,
			extension,
		)
		if lowerSourceAsError != nil {
			test.Fatalf("%s: a number[] member stopped: %v", extension, lowerSourceAsError)
		}
		if !recordSlotView(program, "readonly number[]") {
			test.Fatalf("%s: the number[] read made no view origin", extension)
		}
	}
}

// Writes through the reach stop at compile time, never at run time (Runtime's condition 3, Language's 1):
// push and an index set are roads checkViewArrays stops on a demanded reach, so a later widening of the
// readonly treatment reds here first. Object.assign, one of writingLibraryMembers, never lowers with an
// array as its target, slot reach or not, so V3 needs no stop of its own for it. The alias row is the
// contract's alias program: a (string | number)[] stored under lib through the index signature can't push
// its 1 either, since every array in a program with a slot origin is demanded, so the lie can only be
// there from the start (go/tests/oracle's views_v3/record-slot-alias-lie.ts).
func TestRecordSlotArrayWritesStop(test *testing.T) {
	test.Parallel()
	for _, row := range []struct{ name, source, want string }{
		{"push", `opts.lib.push("x");`, "a checked view's array read through push (not checked yet)"},
		{"index write", `opts.lib[0] = "x";`, "a checked view's array read through SetIndex (not checked yet)"},
		{
			"Object.assign",
			`Object.assign(opts.lib, ["y"]);`,
			"Object.assign on a shape not proven by a plain literal or its const binding",
		},
		{"alias push", `const keys: string[] = ["lib"];
const key = keys[0] ?? "lib";
const alias: (string | number)[] = ["a", 0];
const shared: Options = { lib: [], [key]: alias };
alias.push(1);
console.log(String(shared.lib[1]));`, "a checked view's array read through push (not checked yet)"},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, recordSlotOptions+row.source+"\nconsole.log('ran');\n", ".ts")
			var notYet *NotYet
			if !errors.As(lowerSourceAsError, &notYet) || notYet.What != row.want {
				test.Fatalf("got %v, want NotYet %q", lowerSourceAsError, row.want)
			}
		})
	}
}

// Language's A: a road that reads elements inside the runtime hands none out to check, so on a slot reach
// each stops, one per group: reading (join), copying (slice, a spread) and callbacks (sort).
func TestRecordSlotArrayNonHandoutReadsStop(test *testing.T) {
	test.Parallel()
	for _, row := range []struct{ road, source string }{
		{"join", `console.log(opts.lib.join(","));`},
		{"slice", "const copy = opts.lib.slice();\nconsole.log(String(copy.length));"},
		{"sort", "opts.lib.sort((a, b) => (a < b ? -1 : a > b ? 1 : 0));"},
		{"spread", "const copy = [...opts.lib];\nconsole.log(String(copy.length));"},
	} {
		test.Run(row.road, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, recordSlotOptions+row.source+"\nconsole.log('ran');\n", ".ts")
			want := "a checked view's array read through " + row.road + " (not checked yet)"
			var notYet *NotYet
			if !errors.As(lowerSourceAsError, &notYet) || notYet.What != want {
				test.Fatalf("got %v, want NotYet %q", lowerSourceAsError, want)
			}
		})
	}
}

// Language's B: a reach that comes back out of a Map didn't come from the slot as lowering sees it, and
// its element read stays checked all the same, never raw: the read is a ViewElement with a contract in the
// lowered program (checkViewArrays puts back as a raw ArrayIndex every read it doesn't demand). It's
// demanded because a Map's value reaches allocations the flow graph can't name, and the slot origin turns
// demand on for the program.
func TestRecordSlotArrayMapRoadStaysChecked(test *testing.T) {
	test.Parallel()
	program, lowerSourceAsError := lowerSourceAs(test, recordSlotOptions+`const m = new Map<string, string[]>();
m.set("k", opts.lib);
console.log(m.get("k")![0] ?? "none");
`, ".ts")
	if lowerSourceAsError != nil {
		test.Fatalf("the Map road stopped: %v", lowerSourceAsError)
	}
	if !checkedElementRead(program, `m.get("k")![0]`) {
		test.Fatal("the element read back out of the Map isn't checked")
	}
}

// paths isn't an array: MapLike<string[]> is a dictionary, the slot's one, read by recordReadHeapMember's
// checked heap narrow as before, and no view origin. Beside a second dictionary it keeps today's stop and
// words. A member whose element V3 can't contract, a function here, keeps the array stop's words (Runtime's
// condition 2).
func TestRecordSlotViewLeavesTheRest(test *testing.T) {
	test.Parallel()
	program, lowerSourceAsError := lowerSourceAs(test, recordSlotOptions+`const paths = opts.paths;
console.log(paths ? Object.keys(paths).join(",") : "none");
`, ".ts")
	if lowerSourceAsError != nil {
		test.Fatalf("paths stopped: %v", lowerSourceAsError)
	}
	if len(program.ViewOrigins) != 0 {
		test.Fatalf("paths' read made %d view origins", len(program.ViewOrigins))
	}
	beside := strings.Replace(
		recordSlotOptions,
		"| MapLike<string[]> | undefined;",
		"| MapLike<string[]> | MapLike<number> | undefined;",
		1,
	)
	_, lowerSourceAsError = lowerSourceAs(
		test,
		beside+"const paths = opts.paths;\nconsole.log(paths ? Object.keys(paths).join(\",\") : \"none\");\n",
		".ts",
	)
	var notYet *NotYet
	if !errors.As(lowerSourceAsError, &notYet) ||
		notYet.What != "a dictionary member narrowed to an object kind without a checked runtime tag" {
		test.Fatalf("paths beside a second dictionary: got %v, want today's object-kind NotYet", lowerSourceAsError)
	}
	_, lowerSourceAsError = lowerSourceAs(
		test,
		`interface Hooks { handlers?: (() => void)[]; [name: string]: string | string[] | (() => void)[] | undefined; }
function count(hooks: Hooks): number { const handlers = hooks.handlers; return handlers ? handlers.length : 0; }
`,
		".ts",
	)
	if !errors.As(lowerSourceAsError, &notYet) || notYet.What != recordSlotArrayStop {
		test.Fatalf("a function element: got %v, want NotYet %q", lowerSourceAsError, recordSlotArrayStop)
	}
}

// recordSlotEach is tsc's slot read in a function, the loop handing out each element of rootDirs.
const recordSlotEach = `function each(options: Options): void {
    const dirs = options.rootDirs;
    if (dirs) {
        for (const d of dirs) {
            console.log(d);
        }
    }
}
each(opts);
`

// recordValuesOf is the lowered program's record node (recordValuesNode): whether it can hold a value the
// flow graph can't place, and why.
func recordValuesOf(program *ir.Program) (bool, string) {
	assignAllocationSites(program)
	return newAllocationFlowGraph(program).recordValuesUnknown()
}

// viewedUnknownReasons is why checkViewArrays would take the whole program for viewed: each value
// viewedFrom meets from the program's origins whose reach is Unknown, by its IR type, with its reasons.
// Empty means the origins reach only allocations the graph names.
func viewedUnknownReasons(program *ir.Program) []string {
	assignAllocationSites(program)
	var reasons []string
	newAllocationFlowGraph(
		program,
	).viewedFromNoting(program.ViewOrigins, true, func(value ir.Expression, why []string) {
		reasons = append(reasons, fmt.Sprintf("%T: %s", value, strings.Join(why, "; ")))
	})
	return reasons
}

// Every record's values are one allocation-flow node (Runtime's ruling on #y852c3c), so the slot origin
// reaches the arrays records hold, here the literal's, and not the whole program. The unrelated number[]
// is the regression pin for the widening 2c8671ab made: there the RecordCall was untracked, the origin's
// reach Unknown, and xs.push and xs.join stopped as reads through a checked view. A red names what made
// the origins Unknown (viewedUnknownReasons). The second row holds a (string | number)[] too: viewedFrom
// walks a viewed array literal's elements, its boxed ".ios" and 2 among them, which reach no site since
// Runtime's ruling (follow's scalar constant case) and close on noReachingAllocation alone, which
// viewedFrom skips, so it lowers as the first row does.
func TestRecordSlotValuesAreOneFlowNode(test *testing.T) {
	test.Parallel()
	stringArrays := strings.Replace(recordSlotOptions, `, suffixes: [".ios", 2]`, "", 1)
	for _, row := range []struct{ name, prelude string }{
		{"string arrays", stringArrays},
		{"beside a (string | number)[]", recordSlotOptions},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			base, lowerSourceAsError := lowerSourceAs(test, row.prelude+recordSlotEach, ".ts")
			if lowerSourceAsError != nil {
				test.Fatalf("the slot read stopped: %v", lowerSourceAsError)
			}
			if reasons := viewedUnknownReasons(base); len(reasons) != 0 {
				test.Fatalf("the slot origin makes the whole program viewed:\n%s", strings.Join(reasons, "\n"))
			}
			if unknown, why := recordValuesOf(base); unknown {
				test.Fatalf("a record built from a literal of known arrays has Unknown values: %s", why)
			}
			program, lowerSourceAsError := lowerSourceAs(test, row.prelude+recordSlotEach+`const xs = [1, 2];
xs.push(3);
console.log(xs.join(","));
`, ".ts")
			if lowerSourceAsError != nil {
				test.Fatalf("an unrelated array stopped beside the slot read: %v", lowerSourceAsError)
			}
			if !recordSlotView(program, "readonly string[]") {
				test.Fatal("the slot read made no view origin")
			}
			if handouts := checkedHandouts(program); len(handouts) != 1 || handouts[0] != "string" {
				test.Fatalf("the slot reach's handout isn't checked: %v", handouts)
			}
		})
	}
}

// The empty-reach skip's negatives (Runtime's ruling on #y852c3c): a viewed array's element that reaches
// no site for a reason of its own beside the closing one isn't skipped, so the program is still viewed
// whole and the unrelated xs.push(3) stops. A conditional between a constant and a closure's parameter,
// which the graph marks unknown since a call it doesn't see may pass anything (the MakeClosure arm); and a
// local whose one source is a call to a function with no return, a result with no tracked producer.
func TestRecordSlotUnplacedElementsKeepTheProgramWhole(test *testing.T) {
	test.Parallel()
	for _, row := range []struct{ name, source, reason string }{
		{
			"a constant or a closure's parameter",
			`const make = (extra: string | number, cond: boolean): Options => ({ lib: ["es2020"], suffixes: [".ios", cond ? 2 : extra] });
console.log(String(make(1, true).target));
`,
			"parameter may receive untracked or omitted arguments",
		},
		{"a local with no tracked producer", `function never(): string | number {
    throw new Error("never");
}
const held = never();
const other: Options = { lib: [], suffixes: [".ios", held] };
console.log(String(other.target));
`, "local or result has no tracked producer"},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			base, lowerSourceAsError := lowerSourceAs(test, recordSlotOptions+row.source+recordSlotEach, ".ts")
			if lowerSourceAsError != nil {
				test.Fatalf("the program stopped before its unrelated array: %v", lowerSourceAsError)
			}
			reasons := viewedUnknownReasons(base)
			test.Logf("what views the program whole:\n%s", strings.Join(reasons, "\n"))
			if !strings.Contains(strings.Join(reasons, "\n"), row.reason) {
				test.Fatalf("the unplaced element was skipped: no reason names %q", row.reason)
			}
			_, lowerSourceAsError = lowerSourceAs(test, recordSlotOptions+row.source+recordSlotEach+`const xs = [1, 2];
xs.push(3);
console.log(xs.join(","));
`, ".ts")
			var notYet *NotYet
			if !errors.As(lowerSourceAsError, &notYet) ||
				notYet.What != "a checked view's array read through push (not checked yet)" {
				test.Fatalf("got %v, want the unrelated push to stop in a program viewed whole", lowerSourceAsError)
			}
		})
	}
}

// A record written a value the graph can't place, a closure's parameter, which a call the graph doesn't
// see may pass anything, makes the record node Unknown, named by that write. Every slot reach is then
// Unknown too, so its writes still stop: fail closed, as before the node.
func TestRecordSlotValuesUnplacedFailClosed(test *testing.T) {
	test.Parallel()
	unplaced := recordSlotOptions + `const put = (dirs: string[]): void => {
    opts.rootDirs = dirs;
};
put(["x"]);
` + recordSlotEach
	program, lowerSourceAsError := lowerSourceAs(test, unplaced, ".ts")
	if lowerSourceAsError != nil {
		test.Fatalf("the unplaced write's program stopped: %v", lowerSourceAsError)
	}
	unknown, why := recordValuesOf(program)
	if !unknown ||
		!strings.Contains(why, "a record set in function ") ||
		!strings.Contains(why, "parameter may receive untracked or omitted arguments") {
		test.Fatalf(
			"got unknown %t, %q; want Unknown, named by the record set of the closure's parameter",
			unknown,
			why,
		)
	}
	_, lowerSourceAsError = lowerSourceAs(test, unplaced+"opts.lib.push(\"x\");\n", ".ts")
	var notYet *NotYet
	if !errors.As(lowerSourceAsError, &notYet) ||
		notYet.What != "a checked view's array read through push (not checked yet)" {
		test.Fatalf("got %v, want the push through the slot reach to stop", lowerSourceAsError)
	}
}

// recordValuesNode's sources are only noteRecordWrite's, so a value that enters a record another way
// reaches the record node with no reason added. Three stops keep every such road closed today, each
// pinned here by its own words (Language's should on #y852c3c, J-t76hvmt): an index-signature object
// spread into the options literal (n01), Object.fromEntries spread in (n02), and Object.assign onto the
// record (n03), each putting a (string | number)[] under rootDirs that the string[] slot view then reads.
// When any of these stops lifts, that value must become a noted write or make the node Unknown, and the
// row here goes red first.
func TestRecordValuesEnterOnlyThroughNotedWrites(test *testing.T) {
	test.Parallel()
	const spreadInA = "Refused: a dictionary read through a declared property narrower than its values ("
	const spreadInTs = "Refused: optional property target in Options absent from structural source "
	const assign = "NotYet: Object.assign on a record"
	for _, row := range []struct{ name, source, inA, inTs string }{
		{
			"n01 an index-signature object spread",
			`const extra: { [k: string]: (string | number)[] } = { rootDirs: ["a", 1] };
const filled: Options = { ...extra, lib: [] };
for (const d of filled.rootDirs ?? []) {
    console.log(d.toUpperCase());
}
`,
			spreadInA,
			spreadInTs,
		},
		{
			"n02 Object.fromEntries spread",
			`const filled: Options = { ...Object.fromEntries<(string | number)[]>([["rootDirs", ["a", 1]]]), lib: [] };
for (const d of filled.rootDirs ?? []) {
    console.log(d.toUpperCase());
}
`,
			spreadInA,
			spreadInTs,
		},
		{"n03 Object.assign", `Object.assign(opts, { rootDirs: ["a", 1] });
for (const d of opts.rootDirs ?? []) {
    console.log(d.toUpperCase());
}
`, assign, assign},
	} {
		for _, extension := range []string{".a", ".ts"} {
			want := row.inTs
			if extension == ".a" {
				want = row.inA
			}
			test.Run(row.name+" "+extension, func(test *testing.T) {
				test.Parallel()
				_, lowerSourceAsError := lowerSourceAs(test, recordSlotOptions+row.source, extension)
				if lowerSourceAsError == nil || !strings.HasPrefix(stoppedFor(lowerSourceAsError), want) {
					test.Fatalf(
						"got %v, want the stop %q: a value entering a record without a noted write must stop, or become one",
						lowerSourceAsError,
						want,
					)
				}
			})
		}
	}
}
