package lower

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// narrowedArmLetRow is one program and what each dialect gives it.
type narrowedArmLetRow struct {
	name, source string
	// read is the text the judged read starts at, its last occurrence: where 3350 judges it and the floor records
	// its site.
	read string
	// floor is whether the floor takes the read, which .a refuses in what's words; viewed is whether .ts asks a
	// checked view for it, which leaves a site.
	floor, viewed bool
	// ts is what .ts gives: `STOP` or `AGREE` on every backend; NotYet, in what's words at read, or tsWords at tsAt
	// where tsAt is set; or `LOWERS`, agreeing with Node and printing tsWords natively, as .a does too.
	ts, tsAt, tsWords string
	// what is 3350's words at the read, which .a's refusal begins with, and which both dialects stop with where the
	// floor passes the read over.
	what string
}

// h9tz4xe's program 1, U.v a number and L.v a string, and its program 2, U.v a Map and L.v an array.
const narrowedArmLetH9 = `interface U { kind: number; v: number }
interface L { kind: number; v: string }
type N = U | L;
function makeU(): N { return { kind: 1, v: 7 }; }
function makeL(): L { return { kind: 2, v: "abc" }; }
let flow: N = makeL();
`

const narrowedArmLetH9Map = `interface U { kind: number; v: Map<string, number> }
interface L { kind: number; v: string[] }
type N = U | L;
function makeU(): N { return { kind: 1, v: new Map([["a", 1]]) }; }
function makeL(): L { return { kind: 2, v: ["x", "y"] }; }
let flow: N = makeL();
`

// binder.ts's currentFlow, narrowed to FlowLabel by its assignment and read after a call that may rewrite it:
// FlowLabel's antecedents as binder.ts holds them, a mutable array, and a FlowLabel read by a scalar field.
const narrowedArmLetFlowAntecedents = `interface FlowStart { readonly flags: number; readonly node: string }
interface FlowLabel { readonly flags: number; readonly antecedents: FlowNode[] }
type FlowNode = FlowStart | FlowLabel;
function createStart(): FlowNode { return { flags: 2, node: "start" }; }
function createLabel(): FlowLabel { return { flags: 4, antecedents: [] }; }
let currentFlow: FlowNode = createStart();
function bindChildren(): void { currentFlow = createStart(); }
function bindLoop(): string {
	currentFlow = createLabel();
	bindChildren();
	return String(currentFlow.antecedents.length);
}
console.log(bindLoop());
`

const narrowedArmLetFlow = `interface FlowStart { readonly flags: number; readonly node: string | undefined }
interface FlowLabel { readonly flags: number; readonly id: number; readonly antecedent: FlowNode | undefined }
type FlowNode = FlowStart | FlowLabel;
function createStart(): FlowNode { return { flags: 2, node: "start" }; }
function createLabel(): FlowLabel { return { flags: 4, id: 7, antecedent: undefined }; }
let currentFlow: FlowNode = createStart();
`

const narrowedArmLetFlowRead = `function bindLoop(): string {
	currentFlow = createLabel();
	bindChildren();
	return String(currentFlow.id);
}
console.log(bindLoop());
`

// Language's class arm: a let narrowed by instanceof, then rewritten by a call to the other class (swap) or to
// its own (keep).
const narrowedArmLetShapes = `class Circle {
	readonly radius: number;
	constructor(radius: number) { this.radius = radius; }
	area(): number { return this.radius * 3; }
}
class Square {
	readonly side: string;
	constructor(side: string) { this.side = side; }
	area(): number { return 4; }
}
type Shape = Circle | Square;
let shape: Shape = new Circle(2);
function swap(): void { shape = new Square("s"); }
function keep(): void { shape = new Circle(5); }
`

const narrowedArmLetH9What = "a read of flow narrowed to L where a call may have rewritten it (flow is assigned inside replace)"
const narrowedArmLetFlowWhat = "a read of currentFlow narrowed to FlowLabel where a call may have rewritten it (currentFlow is assigned inside bindChildren)"
const narrowedArmLetCircleWhat = "a read of shape narrowed to Circle where a call may have rewritten it (shape is assigned inside swap)"

var narrowedArmLetRows = []narrowedArmLetRow{
	{
		name: "h9tz4xe program 1 stale",
		source: narrowedArmLetH9 +
			"function replace(): void { flow = makeU(); }\nreplace();\nconsole.log(String(flow.v.length));\n",
		read:   "flow.v.length",
		viewed: true,
		floor:  true,
		ts:     "STOP",
		what:   narrowedArmLetH9What,
	},
	{
		name: "h9tz4xe program 1 honest",
		source: narrowedArmLetH9 +
			"function replace(): void { flow = makeL(); }\nreplace();\nconsole.log(String(flow.v.length));\n",
		read:   "flow.v.length",
		viewed: true,
		floor:  true,
		ts:     "AGREE",
		what:   narrowedArmLetH9What,
	},
	{
		name: "h9tz4xe program 2 stale",
		source: narrowedArmLetH9Map +
			"function replace(): void { flow = makeU(); }\nreplace();\nconsole.log(String(flow.v.length));\n",
		read:    "flow.v.length",
		viewed:  true,
		floor:   true,
		ts:      "NotYet",
		tsAt:    "flow.v.length",
		tsWords: "a checked view of mutable array field v",
		what:    narrowedArmLetH9What,
	},
	{
		name: "h9tz4xe program 2 honest",
		source: narrowedArmLetH9Map +
			"function replace(): void { flow = makeL(); }\nreplace();\nconsole.log(String(flow.v.length));\n",
		read:    "flow.v.length",
		viewed:  true,
		floor:   true,
		ts:      "NotYet",
		tsAt:    "flow.v.length",
		tsWords: "a checked view of mutable array field v",
		what:    narrowedArmLetH9What,
	},
	{
		name:    "FlowLabel antecedents",
		source:  narrowedArmLetFlowAntecedents,
		read:    "currentFlow.antecedents",
		viewed:  true,
		floor:   true,
		ts:      "NotYet",
		tsAt:    "currentFlow.antecedents",
		tsWords: "a checked view of mutable array field antecedents",
		what:    narrowedArmLetFlowWhat,
	},
	{
		name: "FlowLabel stale",
		source: narrowedArmLetFlow +
			"function bindChildren(): void { currentFlow = createStart(); }\n" +
			narrowedArmLetFlowRead,
		read:   "currentFlow.id",
		viewed: true,
		floor:  true,
		ts:     "STOP",
		what:   narrowedArmLetFlowWhat,
	},
	{
		name: "FlowLabel honest",
		source: narrowedArmLetFlow +
			"function bindChildren(): void { currentFlow = createLabel(); }\n" +
			narrowedArmLetFlowRead,
		read:   "currentFlow.id",
		viewed: true,
		floor:  true,
		ts:     "AGREE",
		what:   narrowedArmLetFlowWhat,
	},
	{
		name: "instanceof field stale",
		source: narrowedArmLetShapes +
			"function show(): string { if (shape instanceof Circle) { swap(); return String(shape.radius + 1); } return \"square\"; }\nconsole.log(show());\n",
		read:  "shape.radius",
		floor: true,
		ts:    "NotYet",
		what:  narrowedArmLetCircleWhat,
	},
	{
		name: "instanceof field honest",
		source: narrowedArmLetShapes +
			"function show(): string { if (shape instanceof Circle) { keep(); return String(shape.radius + 1); } return \"square\"; }\nconsole.log(show());\n",
		read:  "shape.radius",
		floor: true,
		ts:    "NotYet",
		what:  narrowedArmLetCircleWhat,
	},
	{
		name: "instanceof method stale",
		source: narrowedArmLetShapes +
			"function show(): string { if (shape instanceof Circle) { swap(); return String(shape.area()); } return \"square\"; }\nconsole.log(show());\n",
		read:  "shape.area",
		floor: true,
		ts:    "NotYet",
		what:  narrowedArmLetCircleWhat,
	},
	{
		name:   "callable field",
		source: "interface A { readonly kind: \"a\"; readonly f: () => number }\ninterface B { readonly kind: \"b\"; readonly v: number }\ntype N = A | B;\nfunction makeA(): A { return { kind: \"a\", f: (): number => 1 }; }\nconst b: B = { kind: \"b\", v: 2 };\nlet node: N = makeA();\nfunction swap(): void { node = b; }\nswap();\nconsole.log(String(node.f()));\n",
		read:   "node.f()",
		viewed: true,
		floor:  true,
		ts:     "STOP",
		what:   "a read of node narrowed to A where a call may have rewritten it (node is assigned inside swap)",
	},
	{
		name: "element read elsewhere",
		source: narrowedArmLetH9 +
			"function replace(): void { flow = makeU(); }\nconst other: L = makeL();\nconsole.log(other[\"v\"]);\nreplace();\nconsole.log(String(flow.v.length));\n",
		read:   "flow.v.length",
		viewed: true,
		floor:  true,
		ts:     "NotYet",
		what:   narrowedArmLetH9What,
	},
	{
		name: "closure at the declared union",
		source: narrowedArmLetShapes +
			"function show(): string { if (shape instanceof Circle) { const describe = (): string => shape instanceof Circle ? \"circle\" : \"square\"; swap(); return describe(); } return \"none\"; }\nconsole.log(show());\n",
		read:    "shape instanceof Circle ?",
		ts:      "LOWERS",
		tsWords: "square\n",
	},
	{
		name:   "tuple arm",
		source: "let pair: [\"s\", string] | [\"n\", number] = [\"s\", \"x\"];\nfunction swap(): void { pair = [\"n\", 1]; }\nfunction show(): string { if (pair[0] === \"s\") { swap(); return pair[1].toUpperCase(); } return \"n\"; }\nconsole.log(show());\n",
		read:   "pair[1]",
		ts:     "NotYet",
		what:   "a read of pair narrowed to [\"s\", string] where a call may have rewritten it (pair is assigned inside swap)",
	},
	{
		name:   "array arm",
		source: "let list: string[] | number[] = [\"a\", \"b\"];\nfunction swap(): void { list = [1]; }\nswap();\nconsole.log(String(list.length));\n",
		read:   "list.length",
		ts:     "NotYet",
		what:   "a read of list narrowed to string[] where a call may have rewritten it (list is assigned inside swap)",
	},
	{
		name:   "scalar arm",
		source: "type Mode = \"project\" | \"build\" | \"server\";\nlet mode: Mode = \"project\";\nlet traces = 0;\nfunction count(): number { traces++; return traces; }\nfunction startTracing(next: Mode): string {\n\tmode = next;\n\tconst first = count();\n\treturn mode === \"build\" ? \"build \" + String(first) : mode === \"server\" ? \"server\" : \"project\";\n}\nconsole.log(startTracing(\"server\"));\n",
		read:   "mode === \"server\"",
		ts:     "NotYet",
		what:   "a read of mode narrowed to \"project\" | \"server\" where a call may have rewritten it (mode is assigned inside startTracing)",
	},
	{
		name: "nothing between",
		source: narrowedArmLetH9 +
			"function replace(): void { flow = makeU(); }\nconsole.log(String(flow.v.length));\nreplace();\n",
		read:    "flow.v.length",
		ts:      "LOWERS",
		tsWords: "3\n",
	},
}

// The checker keeps a binding's narrowing across a call that writes it (#h9tz4xe): after flow = makeL(),
// replace() writes a U, and flow.v.length reads the U through L's layout. Rule 3350 stopped every such read as
// not yet. Adamic's ruling on #qjcwp8v gives the binding road property road 1's floor (narrowedArmView): where
// the binding is narrowed to an arm whose every member is stored as an object, the read goes in .ts through a
// checked view of the binding's declared type, so a stale arm stops loudly at the field it lacks, exit 70, on
// release native, sanitized native and the JavaScript backend alike (`STOP`), and an honest one, whose call writes
// the narrowed arm, reads and agrees with Node (`AGREE`). In .a it's refused at the read in road 1's words with the
// binding's fix. The rows, each measured (J-7bj9wv1, J-wp2d43y):
//   - #h9tz4xe's program 1 (U.v a number, L.v a string) stops where Node prints undefined, and its honest twin
//     agrees. Its program 2 (L.v an array) and binder.ts's own FlowLabel shape (antecedents: FlowNode[]) keep the
//     view's own not yet, "a checked view of mutable array field", which fails closed: binder.ts's currentFlow
//     sites wait on a view that holds a mutable array field. A FlowLabel read by a scalar field (id) stops stale
//     and agrees honest.
//   - Language's class arm, a let narrowed by instanceof to Circle and rewritten by a call to a Square: a view of
//     a class arm registers, then refuses its nominal class contract at the read it demands, a gap in the view
//     and not a program 0.1 forbids, so in .ts the floor leaves a class arm to 3350's not yet before any view is
//     asked, no site, and the field read and the method call stop there. The method call never dispatches
//     through the stale class's slot. .a refuses each, as ruled.
//   - An interface arm holding a callable field, tagged "a" beside "b": the read's value is tested for its tag in
//     place of a view (narrowingTagCheck, #ga8cxre), so the stale B stops there, exit 70, where Node throws calling
//     the B's missing f.
//   - A view the program also reads by element access elsewhere (other["v"]) is refused as it registers, "view
//     member read by element access is not yet checked": in .ts the floor gives 3350's not yet at the read in that
//     refusal's place (narrowedArmViewGap), with the site the view was asked at.
//   - A closure made inside the narrowed branch and called after the rewrite reads the binding at its declared
//     union, since tsc drops a captured let's narrowing there, so it lowers and agrees with Node in .ts and .a
//     alike, with no site (Language's over-refusal check).
//   - An array arm and a scalar arm, tracing.ts:76's mode narrowed to "project" | "server", aren't stored as
//     objects, so they keep 3350's not yet in both dialects, as does any Map, Set, record, closure or string arm.
//     So does a tuple arm: lowering stores it as an object, but it's an array at run time, one of the array-like
//     arms the ruling keeps out (without that exclusion the floor took it: .a refused it, and .ts met its own gap).
//
// Each row whose view .ts asks for records a site at its read (narrowedArmViewSites) and each it doesn't, the class
// arm, those three arms, the closure and a read with nothing between, records none.
// Ruling: Adamic.md#narrowing.read-after-writing-call.
func TestNarrowedArmLetRead(test *testing.T) {
	test.Parallel()
	for _, row := range narrowedArmLetRows {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			at := narrowedArmLetAt(test, row.source, row.read, ".ts")
			sites := narrowedArmViewedAt(test, row.source)
			if row.viewed != (len(sites) > 0) ||
				len(sites) > 0 && (len(sites) != 1 || !strings.HasSuffix(sites[0], at)) {
				test.Fatalf("want a view taken %v at %s, got sites %v", row.viewed, at, sites)
			}
			switch row.ts {
			case "STOP", "AGREE":
				classes, observed := narrowedArmLetClasses(test, row.source)
				for backend, class := range classes {
					if class != row.ts {
						test.Fatalf("want %s on every backend, got %s on %s; %s", row.ts, class, backend, observed)
					}
				}
			case "NotYet":
				_, lowerSourceAsError := lowerSourceAs(test, row.source, ".ts")
				where, words := at, row.what
				if row.tsAt != "" {
					where, words = narrowedArmLetAt(test, row.source, row.tsAt, ".ts"), row.tsWords
				}
				var notYet *NotYet
				if !errors.As(lowerSourceAsError, &notYet) ||
					!strings.HasSuffix(notYet.Where, where) ||
					notYet.What != words {
					test.Fatalf("in .ts want a not yet at %s, %q, got %v", where, words, lowerSourceAsError)
				}
			case "LOWERS":
				program := lowersAndAgreesWithNodeAs(test, row.source, ".ts")
				narrowedArmLetNativesPrint(test, program, row.tsWords)
			default:
				test.Fatalf("row %s wants %q in .ts", row.name, row.ts)
			}
			where := narrowedArmLetAt(test, row.source, row.read, ".a")
			switch {
			case row.floor:
				_, lowerSourceAsError := lowerSourceAs(test, row.source, ".a")
				want := where +
					": Adamic 0.1 refuses " +
					row.what +
					": the narrowing is kept across the call, which nothing proves leaves it holding; " +
					narrowedArmBindingFix
				var refused *Refused
				if !errors.As(lowerSourceAsError, &refused) || !strings.HasSuffix(lowerSourceAsError.Error(), want) {
					test.Fatalf("in .a want a refusal ending %q, got %v", want, lowerSourceAsError)
				}
			case row.ts == "NotYet":
				_, lowerSourceAsError := lowerSourceAs(test, row.source, ".a")
				var notYet *NotYet
				if !errors.As(lowerSourceAsError, &notYet) ||
					!strings.HasSuffix(notYet.Where, where) ||
					notYet.What != row.what {
					test.Fatalf("in .a want a not yet at %s, %q, got %v", where, row.what, lowerSourceAsError)
				}
			default:
				program := lowersAndAgreesWithNodeAs(test, row.source, ".a")
				narrowedArmLetNativesPrint(test, program, row.tsWords)
			}
		})
	}
}

// narrowedArmLetAt is where the last occurrence of read starts in source, as main<extension>:line:column.
func narrowedArmLetAt(test *testing.T, source, read, extension string) string {
	test.Helper()
	index := strings.LastIndex(source, read)
	if index < 0 {
		test.Fatalf("%q is not in the source", read)
	}
	return "main" +
		extension +
		":" +
		strconv.Itoa(strings.Count(source[:index], "\n")+1) +
		":" +
		strconv.Itoa(index-strings.LastIndex(source[:index], "\n"))
}

// narrowedArmLetClasses lowers source as .ts and names each run against Node's (enumTagSwingClass): release native,
// sanitized native and the JavaScript backend, with what each printed for a failure's words.
func narrowedArmLetClasses(test *testing.T, source string) (map[string]string, string) {
	test.Helper()
	program, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	if lowerSourceAsError != nil {
		test.Fatalf("want the checked view to lower it, got %v", lowerSourceAsError)
	}
	node := runAgreementNode(test, writeAgreementSource(test, "main.ts", source))
	classes := map[string]string{}
	observed := "Node exit " + strconv.Itoa(node.code) + " stdout " + strconv.Quote(string(node.stdout))
	for _, sanitize := range []bool{false, true} {
		code, stdout, stderr := narrowedArmLetNative(test, program, sanitize)
		backend := "release native"
		if sanitize {
			backend = "sanitized native"
		}
		classes[backend] = enumTagSwingClass(code, stdout, stderr, node)
		observed += ", " +
			backend +
			" exit " +
			strconv.Itoa(code) +
			" stdout " +
			strconv.Quote(stdout) +
			" stderr " +
			strconv.Quote(narrowedArmLetClip(stderr))
	}
	generated := runAgreementNode(test, writeAgreementSource(test, "generated.mjs", javascript.JavaScript(program)))
	classes["JavaScript"] = enumTagSwingClass(generated.code, string(generated.stdout), string(generated.stderr), node)
	observed += ", JavaScript exit " +
		strconv.Itoa(generated.code) +
		" stdout " +
		strconv.Quote(string(generated.stdout)) +
		" stderr " +
		strconv.Quote(narrowedArmLetClip(string(generated.stderr)))
	return classes, observed
}

func narrowedArmLetClip(text string) string {
	if len(text) > 300 {
		return text[:300]
	}
	return text
}

// narrowedArmLetNativesPrint fails t unless program, built release and sanitized, exits 0 printing want.
func narrowedArmLetNativesPrint(test *testing.T, program *ir.Program, want string) {
	test.Helper()
	for _, sanitize := range []bool{false, true} {
		if code, stdout, stderr := narrowedArmLetNative(test, program, sanitize); code != 0 || stdout != want {
			test.Fatalf(
				"native (sanitized %v): exit %d stdout %q stderr %.300q; want 0 and %q",
				sanitize,
				code,
				stdout,
				stderr,
				want,
			)
		}
	}
}

// narrowedArmLetNative builds program natively, sanitized (ASan and UBSan, as brandedNative builds it) or not, and
// runs it.
func narrowedArmLetNative(test *testing.T, program *ir.Program, sanitize bool) (int, string, string) {
	test.Helper()
	if sanitize {
		return brandedNative(test, program)
	}
	binary := filepath.Join(test.TempDir(), "native")
	if buildError := native.Build(native.C(program), binary, native_runtime.Options{}); buildError != nil {
		test.Fatal(buildError)
	}
	command := exec.Command(binary)
	command.Env = os.Environ()
	var out bytes.Buffer
	var errs bytes.Buffer
	command.Stdout, command.Stderr = &out, &errs
	code := 0
	if runError := command.Run(); runError != nil {
		var exit *exec.ExitError
		if !errors.As(runError, &exit) {
			test.Fatal(runError)
		}
		code = exit.ExitCode()
	}
	return code, out.String(), errs.String()
}

// Language's nv2, nv6, nv8 and nv9 from #p6vawef (language/probe-never-between), as she wrote them: a let narrowed
// to NodeB by its first check, a call to flip, which writes a NodeA, then node.kind === K.B and a read past both
// checks the checker types never. Node prints "stray object", "count [object Object]1" and "label true", and throws
// a TypeError at nv9's other.kind.toUpperCase(). The arm read node.kind is the floor's now, so it records a site:
// in .ts it reads through NodeB's checked view, where a NodeA's kind is held at the same representation, and each
// program goes on to its never read, which rule 3340 stops as not yet; in .a the arm read is refused.
// Ruling: Adamic.md#narrowing.read-after-writing-call.
func TestNarrowedArmLetNeverBetween(test *testing.T) {
	test.Parallel()
	const prefix = `enum K { A = 1, B = 2 }
interface NodeA { readonly kind: K.A; readonly a: number }
interface NodeB { readonly kind: K.B; readonly b: number }
type N = NodeA | NodeB;
function stray(value: unknown): string { return "stray " + typeof value; }
function describe(start: N): string {
	let node: N = start;
	const flip = (): void => { node = { kind: K.A, a: 1 }; };
	if (node.kind === K.A) return 'a';
	flip();
	if (node.kind === K.B) return 'b';
`
	const end = "\n}\nconsole.log(describe({ kind: K.B, b: 2 }));\n"
	const armRead = "node.kind === K.B"
	const armWhat = "a read of node narrowed to NodeB where a call may have rewritten it (node is assigned inside a function)"
	for _, probe := range []struct{ name, source string }{
		{"nv2", prefix + "\t{ const seen: unknown = node; return stray(seen); }" + end},
		{"nv6", prefix + "\t{ const count: number = node; return \"count \" + String(count + 1); }" + end},
		{"nv8", prefix +
			"\t{ const other: { readonly label: string } = node; return \"label \" + " +
			"String(other.label === undefined); }" +
			end},
		{"nv9", prefix + "\t{ const other: { readonly kind: string } = node; return other.kind.toUpperCase(); }" + end},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			at := narrowedArmLetAt(test, probe.source, armRead, ".ts")
			if sites := narrowedArmViewedAt(test, probe.source); len(sites) != 1 || !strings.HasSuffix(sites[0], at) {
				test.Fatalf("want the one site at %s, got %v", at, sites)
			}
			_, lowerSourceAsError := lowerSourceAs(test, probe.source, ".ts")
			var notYet *NotYet
			if want := narrowedArmLetAt(
				test,
				probe.source,
				"node; return",
				".ts",
			); !errors.As(lowerSourceAsError, &notYet) ||
				!strings.HasSuffix(notYet.Where, want) ||
				notYet.What != neverReadCallWrittenWhat {
				test.Fatalf(
					"in .ts want a not yet at %s, %q, got %v",
					want,
					neverReadCallWrittenWhat,
					lowerSourceAsError,
				)
			}
			_, lowerSourceAsError = lowerSourceAs(test, probe.source, ".a")
			want := narrowedArmLetAt(test, probe.source, armRead, ".a") +
				": Adamic 0.1 refuses " +
				armWhat +
				": the narrowing is kept across the call, which nothing proves leaves it holding; " +
				narrowedArmBindingFix
			var refused *Refused
			if !errors.As(lowerSourceAsError, &refused) || !strings.HasSuffix(lowerSourceAsError.Error(), want) {
				test.Fatalf("in .a want a refusal ending %q, got %v", want, lowerSourceAsError)
			}
		})
	}
}
