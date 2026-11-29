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

	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
)

// The checker keeps a binding's narrowing across a call that writes it (#h9tz4xe): after flow = makeL(),
// replace() writes a U, and flow.v.length reads the U through L's layout. Rule 3350 stopped every such read as
// not yet. Adamic's ruling on #qjcwp8v gives the binding road property road 1's floor (narrowedArmView): where
// the binding is narrowed to an arm whose every member is stored as an object, the read goes in .ts through a
// checked view of the binding's declared type, so a stale arm stops loudly at the field it lacks, exit 70, on
// release native, sanitized native and the JavaScript backend alike (STOP), and an honest one, whose call
// writes the narrowed arm, reads and agrees with Node (AGREE). In .a it's refused in road 1's words with the
// binding's fix. The rows are #h9tz4xe's two programs, a FlowNode-shaped twin of binder.ts's currentFlow
// narrowed to FlowLabel, and Language's let narrowed by instanceof to a class arm, whose field read stops and
// whose method call keeps the view's callable not yet, so it never dispatches through the stale class. A
// closure made inside the narrowed branch and called after the rewrite reads the binding at its declared
// union, since tsc drops a captured let's narrowing there, so it lowers and agrees with Node in .ts and .a
// alike, with no site (Language's over-refusal check). An array arm and a scalar arm, tracing.ts:76's mode
// narrowed to "project" | "server", aren't stored as objects, so they keep 3350's not yet in both. Each row
// the floor takes records a site at its read (narrowedArmViewSites) and each it passes over records none.
func TestNarrowedArmLetRead(t *testing.T) {
	t.Parallel()
	for _, row := range narrowedArmLetRows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			at := narrowedArmLetAt(t, row.source, row.read, ".ts")
			sites := narrowedArmViewedAt(t, row.source)
			t.Logf("%s: sites %v", row.name, sites)
			if viewed := row.want == "STOP" || row.want == "AGREE"; viewed != (len(sites) > 0) {
				t.Fatalf("want a view taken %v, got sites %v", viewed, sites)
			}
			if len(sites) > 0 && (len(sites) != 1 || !strings.HasSuffix(sites[0], at)) {
				t.Fatalf("want the one site at %s, got %v", at, sites)
			}
			switch row.want {
			case "STOP", "AGREE":
				classes, observed := narrowedArmLetClasses(t, row.source)
				t.Logf("%s: %v; %s", row.name, classes, observed)
				for backend, class := range classes {
					if class != row.want {
						t.Fatalf("want %s on every backend, got %s on %s; %s", row.want, class, backend, observed)
					}
				}
				_, err := lowerSourceAs(t, row.source, ".a")
				var refused *Refused
				want := narrowedArmLetAt(t, row.source, row.read, ".a") + ": Adamic 0.1 refuses " + row.what + ": the narrowing is kept across the call, which nothing proves leaves it holding; " + narrowedArmBindingFix
				t.Logf("%s in .a: %v", row.name, err)
				if !errors.As(err, &refused) || !strings.HasSuffix(err.Error(), want) {
					t.Fatalf("in .a want a refusal ending %q, got %v", want, err)
				}
			case "NotYet":
				for _, extension := range []string{".ts", ".a"} {
					_, err := lowerSourceAs(t, row.source, extension)
					var notYet *NotYet
					t.Logf("%s in %s: %v", row.name, extension, err)
					if want := narrowedArmLetAt(t, row.source, row.read, extension); !errors.As(err, &notYet) || !strings.HasSuffix(notYet.Where, want) || notYet.What != row.what {
						t.Fatalf("in %s want a not yet at %s, %q, got %v", extension, want, row.what, err)
					}
				}
			case "LOWERS":
				for _, extension := range []string{".ts", ".a"} {
					program := lowersAndAgreesWithNodeAs(t, row.source, extension)
					for _, sanitize := range []bool{false, true} {
						if code, stdout, stderr := narrowedArmLetNative(t, program, sanitize); code != 0 || stdout != row.what {
							t.Fatalf("%s native (sanitized %v): exit %d stdout %q stderr %.300q; want 0 and %q", extension, sanitize, code, stdout, stderr, row.what)
						}
					}
				}
			default:
				t.Fatalf("row %s wants %q", row.name, row.want)
			}
		})
	}
}

// narrowedArmLetRow is a program, read the text the judged read starts (its last occurrence), what the words its
// stop says (3350's, which .a's refusal begins with), or, for a row that lowers, what Node prints.
type narrowedArmLetRow struct{ name, source, read, want, what string }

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

// binder.ts's currentFlow, narrowed to FlowLabel by its assignment and read after a call that rewrites it.
const narrowedArmLetFlow = `interface FlowStart { readonly flags: number; readonly node: string }
interface FlowLabel { readonly flags: number; readonly antecedents: FlowNode[] }
type FlowNode = FlowStart | FlowLabel;
function createStart(): FlowNode { return { flags: 2, node: "start" }; }
function createLabel(): FlowLabel { return { flags: 4, antecedents: [] }; }
let currentFlow: FlowNode = createStart();
`

const narrowedArmLetFlowRead = `function bindLoop(): string {
	currentFlow = createLabel();
	bindChildren();
	return String(currentFlow.antecedents.length);
}
console.log(bindLoop());
`

// Language's class arm: a let narrowed by instanceof, then rewritten by a call to the other class.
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
	{"h9tz4xe program 1 stale", narrowedArmLetH9 + "function replace(): void { flow = makeU(); }\nreplace();\nconsole.log(String(flow.v.length));\n", "flow.v.length", "STOP", narrowedArmLetH9What},
	{"h9tz4xe program 1 honest", narrowedArmLetH9 + "function replace(): void { flow = makeL(); }\nreplace();\nconsole.log(String(flow.v.length));\n", "flow.v.length", "AGREE", narrowedArmLetH9What},
	{"h9tz4xe program 2 stale", narrowedArmLetH9Map + "function replace(): void { flow = makeU(); }\nreplace();\nconsole.log(String(flow.v.length));\n", "flow.v.length", "STOP", narrowedArmLetH9What},
	{"h9tz4xe program 2 honest", narrowedArmLetH9Map + "function replace(): void { flow = makeL(); }\nreplace();\nconsole.log(String(flow.v.length));\n", "flow.v.length", "AGREE", narrowedArmLetH9What},
	{"FlowNode stale", narrowedArmLetFlow + "function bindChildren(): void { currentFlow = createStart(); }\n" + narrowedArmLetFlowRead, "currentFlow.antecedents", "STOP", narrowedArmLetFlowWhat},
	{"FlowNode honest", narrowedArmLetFlow + "function bindChildren(): void { currentFlow = createLabel(); }\n" + narrowedArmLetFlowRead, "currentFlow.antecedents", "AGREE", narrowedArmLetFlowWhat},
	{"instanceof field stale", narrowedArmLetShapes + "function show(): string { if (shape instanceof Circle) { swap(); return String(shape.radius + 1); } return \"square\"; }\nconsole.log(show());\n", "shape.radius", "STOP", narrowedArmLetCircleWhat},
	{"instanceof field honest", narrowedArmLetShapes + "function show(): string { if (shape instanceof Circle) { keep(); return String(shape.radius + 1); } return \"square\"; }\nconsole.log(show());\n", "shape.radius", "AGREE", narrowedArmLetCircleWhat},
	{"instanceof method stale", narrowedArmLetShapes + "function show(): string { if (shape instanceof Circle) { swap(); return String(shape.area()); } return \"square\"; }\nconsole.log(show());\n", "shape.area", "NotYet", "MEASURE"},
	{"closure at the declared union", narrowedArmLetShapes + "function show(): string { if (shape instanceof Circle) { const describe = (): string => shape instanceof Circle ? \"circle\" : \"square\"; swap(); return describe(); } return \"none\"; }\nconsole.log(show());\n", "shape instanceof Circle ?", "LOWERS", "square\n"},
	{"closure through the union's method", narrowedArmLetShapes + "function show(): string { if (shape instanceof Circle) { const describe = (): string => String(shape.area()); swap(); return describe(); } return \"none\"; }\nconsole.log(show());\n", "shape.area", "LOWERS", "4\n"},
	{"array arm", "let list: string[] | number[] = [\"a\", \"b\"];\nfunction swap(): void { list = [1]; }\nswap();\nconsole.log(String(list.length));\n", "list.length", "NotYet", "MEASURE"},
	{"tuple arm", "let pair: [\"s\", string] | [\"n\", number] = [\"s\", \"x\"];\nfunction swap(): void { pair = [\"n\", 1]; }\nfunction show(): string { if (pair[0] === \"s\") { swap(); return pair[1].toUpperCase(); } return \"n\"; }\nconsole.log(show());\n", "pair[1]", "NotYet", "MEASURE"},
	{"scalar arm", "type Mode = \"project\" | \"build\" | \"server\";\nlet mode: Mode = \"project\";\nlet traces = 0;\nfunction count(): number { traces++; return traces; }\nfunction startTracing(next: Mode): string {\n\tmode = next;\n\tconst first = count();\n\treturn mode === \"build\" ? \"build \" + String(first) : mode === \"server\" ? \"server\" : \"project\";\n}\nconsole.log(startTracing(\"server\"));\n", "mode === \"server\"", "NotYet", "a read of mode narrowed to \"project\" | \"server\" where a call may have rewritten it (mode is assigned inside startTracing)"},
	{"nothing between", narrowedArmLetH9 + "function replace(): void { flow = makeU(); }\nconsole.log(String(flow.v.length));\nreplace();\n", "flow.v.length", "LOWERS", "3\n"},
}

// narrowedArmLetAt is where the last occurrence of read starts in source, as main<extension>:line:column.
func narrowedArmLetAt(t *testing.T, source, read, extension string) string {
	t.Helper()
	index := strings.LastIndex(source, read)
	if index < 0 {
		t.Fatalf("%q is not in the source", read)
	}
	return "main" + extension + ":" + strconv.Itoa(strings.Count(source[:index], "\n")+1) + ":" + strconv.Itoa(index-strings.LastIndex(source[:index], "\n"))
}

// narrowedArmLetClasses lowers source as .ts and names each run against Node's (enumTagSwingClass): release native,
// sanitized native and the JavaScript backend, with what each printed for a failure's words.
func narrowedArmLetClasses(t *testing.T, source string) (map[string]string, string) {
	t.Helper()
	program, err := lowerSourceAs(t, source, ".ts")
	if err != nil {
		t.Fatalf("want the checked view to lower it, got %v", err)
	}
	node := runAgreementNode(t, writeAgreementSource(t, "main.ts", source))
	classes := map[string]string{}
	observed := "Node exit " + strconv.Itoa(node.code) + " stdout " + strconv.Quote(string(node.stdout))
	for _, sanitize := range []bool{false, true} {
		code, stdout, stderr := narrowedArmLetNative(t, program, sanitize)
		backend := "release native"
		if sanitize {
			backend = "sanitized native"
		}
		classes[backend] = enumTagSwingClass(code, stdout, stderr, node)
		observed += ", " + backend + " exit " + strconv.Itoa(code) + " stdout " + strconv.Quote(stdout) + " stderr " + strconv.Quote(narrowedArmLetClip(stderr))
	}
	generated := runAgreementNode(t, writeAgreementSource(t, "generated.mjs", javascript.JavaScript(program)))
	classes["JavaScript"] = enumTagSwingClass(generated.code, string(generated.stdout), string(generated.stderr), node)
	observed += ", JavaScript exit " + strconv.Itoa(generated.code) + " stdout " + strconv.Quote(string(generated.stdout)) + " stderr " + strconv.Quote(narrowedArmLetClip(string(generated.stderr)))
	return classes, observed
}

func narrowedArmLetClip(text string) string {
	if len(text) > 300 {
		return text[:300]
	}
	return text
}

// narrowedArmLetNative builds program natively, sanitized (ASan and UBSan, as brandedNative builds it) or not, and
// runs it.
func narrowedArmLetNative(t *testing.T, program *ir.Program, sanitize bool) (int, string, string) {
	t.Helper()
	if sanitize {
		return brandedNative(t, program)
	}
	binary := filepath.Join(t.TempDir(), "native")
	if err := native.Build(native.C(program), binary, native_runtime.Options{}); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(binary)
	command.Env = os.Environ()
	var out, errs bytes.Buffer
	command.Stdout, command.Stderr = &out, &errs
	code := 0
	if err := command.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatal(err)
		}
		code = exit.ExitCode()
	}
	return code, out.String(), errs.String()
}

// Language's nv2, nv6, nv8 and nv9 from #p6vawef (language/probe-never-between), as she wrote them: a let narrowed
// to NodeB by its first check, a call to flip, which writes a NodeA, then node.kind === K.B and a read past both
// checks the checker types never. The arm read node.kind is the floor's now: in .ts it reads through NodeB's
// checked view, and in .a it's refused there.
func TestNarrowedArmLetNeverBetween(t *testing.T) {
	t.Parallel()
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
	const armWhat = "a read of node narrowed to NodeB where a call may have rewritten it (node is assigned inside a function)"
	for _, probe := range []struct{ name, source, read, what string }{
		{"nv2", prefix + "\t{ const seen: unknown = node; return stray(seen); }" + end, "node; return", "MEASURE"},
		{"nv6", prefix + "\t{ const count: number = node; return \"count \" + String(count + 1); }" + end, "node; return", "MEASURE"},
		{"nv8", prefix + "\t{ const other: { readonly label: string } = node; return \"label \" + String(other.label === undefined); }" + end, "node; return", "MEASURE"},
		{"nv9", prefix + "\t{ const other: { readonly kind: string } = node; return other.kind.toUpperCase(); }" + end, "node; return", "MEASURE"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()
			node := runAgreementNode(t, writeAgreementSource(t, "main.ts", probe.source))
			t.Logf("%s Node: exit %d stdout %q stderr %.200q", probe.name, node.code, node.stdout, node.stderr)
			sites := narrowedArmViewedAt(t, probe.source)
			t.Logf("%s sites %v", probe.name, sites)
			_, err := lowerSourceAs(t, probe.source, ".ts")
			t.Logf("%s .ts: %v", probe.name, err)
			if err == nil {
				classes, observed := narrowedArmLetClasses(t, probe.source)
				t.Logf("%s classes %v; %s", probe.name, classes, observed)
			}
			_, err = lowerSourceAs(t, probe.source, ".a")
			t.Logf("%s .a: %v", probe.name, err)
			_ = armWhat
			_ = probe.read
			_ = probe.what
			t.Fatal("measuring")
		})
	}
}

func TestNarrowedArmLetMeasure(t *testing.T) {
	t.Parallel()
	const flowID = "interface FlowStart { readonly flags: number; readonly node: string | undefined }\ninterface FlowLabel { readonly flags: number; readonly id: number; readonly antecedent: FlowNode | undefined }\ntype FlowNode = FlowStart | FlowLabel;\nfunction createStart(): FlowNode { return { flags: 2, node: \"start\" }; }\nfunction createLabel(): FlowLabel { return { flags: 4, id: 7, antecedent: undefined }; }\nlet currentFlow: FlowNode = createStart();\n"
	const flowIDRead = "function bindLoop(): string {\n\tcurrentFlow = createLabel();\n\tbindChildren();\n\treturn String(currentFlow.id);\n}\nconsole.log(bindLoop());\n"
	const union = sameUnionArms + "function starts(): Flow { return { flags: 1, items: undefined, mutation: undefined }; }\nfunction mutates(): Mutation { return { flags: 2, items: [\"a\"], mutation: true }; }\n"
	invariance := func(write, read string) string {
		return union + "function use(start: Flow): string {\n\tlet flow: Flow = start;\n\tconst replace = (): void => { flow = " + write + "; };\n\tconst view: Flow | undefined = flow;\n\tflow = mutates();\n\treplace();\n\treturn " + read + ";\n}\nconsole.log(use(starts()));\n"
	}
	const aliasPrefix = kindPredicateTypes + kindAliasValues + "function first(): N { return a; }\nlet current: N = first();\nfunction swap(): void { current = b; }\n"
	const aliasTypes = "enum K { A = 1, B = 2, C = 3 }\ninterface Node { readonly kind: K }\ninterface NA extends Node { readonly kind: K.A; readonly a: string }\ninterface NB extends Node { readonly kind: K.B; readonly b: number }\nconst na: NA = { kind: K.A, a: 'yes' };\nconst nb: NB = { kind: K.B, b: 7 };\n"
	const aliasBody = "const kind = node.kind; reset(); switch (kind) { case K.A: return node.a; default: return 'x'; } }\nconsole.log(f(na, nb));\n"
	const aliasOpenBody = "const kind = node.kind; reset(); switch (kind) { case K.A: return node.a.toFixed(0); default: return 'other'; } }\nconsole.log(show(a, b));\n"
	for _, probe := range []struct{ name, source string }{
		{"flow id stale", flowID + "function bindChildren(): void { currentFlow = createStart(); }\n" + flowIDRead},
		{"flow id honest", flowID + "function bindChildren(): void { currentFlow = createLabel(); }\n" + flowIDRead},
		{"instanceof method stale", narrowedArmLetShapes + "function show(): string { if (shape instanceof Circle) { swap(); return String(shape.area()); } return \"square\"; }\nconsole.log(show());\n"},
		{"instanceof method honest", narrowedArmLetShapes + "function show(): string { if (shape instanceof Circle) { keep(); return String(shape.area()); } return \"square\"; }\nconsole.log(show());\n"},
		{"tuple arm", "let pair: [\"s\", string] | [\"n\", number] = [\"s\", \"x\"];\nfunction swap(): void { pair = [\"n\", 1]; }\nfunction show(): string { if (pair[0] === \"s\") { swap(); return pair[1].toUpperCase(); } return \"n\"; }\nconsole.log(show());\n"},
		{"invariance items stale", invariance("starts()", "String(flow.items.length)")},
		{"invariance items honest", invariance("mutates()", "String(flow.items.length)")},
		{"invariance mutation stale", invariance("starts()", "String(flow.mutation)")},
		{"invariance mutation honest", invariance("mutates()", "String(flow.mutation)")},
		{"alias keeps 3350", aliasPrefix + "function show(): string { const kind = current.kind; swap(); switch (kind) { case K.A: return `a ${current.a}`; default: return 'b'; } }\nconsole.log(show());\n"},
		{"alias default_parameter", kindPredicateTypes + kindAliasValues + "function show(node: N, swap = (): void => { node = b; }): string { const kind = node.kind; swap(); switch (kind) { case K.A: return node.a.toFixed(0); default: return 'other'; } }\nconsole.log(show(a));\n"},
		{"alias parameter", aliasTypes + "function f(node: NA | NB, other: NA | NB): string { const reset = () => { node = other; }; " + aliasBody},
		{"alias let", aliasTypes + "function f(start: NA | NB, other: NA | NB): string { let node = start; const reset = () => { node = other; }; " + aliasBody},
		{"alias parameter_open", kindPredicateTypes + kindAliasValues + "function show(node: N, other: N): string { const reset = (): void => { node = other; }; " + aliasOpenBody},
		{"alias let_open", kindPredicateTypes + kindAliasValues + "function show(start: N, other: N): string { let node = start; const reset = (): void => { node = other; }; " + aliasOpenBody},
		{"read number-as-string", narrowedArmString + "function replace(): void { flow = makeU(); }\nreplace();\n" + narrowedArmRead},
		{"read three-arms-to-one", narrowedArmTagged + "let flow: U | L | undefined = makeL();\nfunction replace(): void { flow = makeU(); }\nreplace();\n" + narrowedArmRead},
		{"read loop-back-edge", narrowedArmTagged + "function run(start: N): number {\n\tlet flow: N = start;\n\tconst replace = (): void => { flow = makeU(); };\n\tif (flow.kind !== 2) return 0;\n\tlet result = 0;\n\tfor (let i = 0; i < 2; i++) {\n\t\tresult = flow.v.length;\n\t\treplace();\n\t}\n\treturn result;\n}\nconsole.log(String(run(makeL())));\n"},
		{"read call-after-assignment", narrowedArmTagged + "let flow: N;\nfunction replace(): void { flow = makeU(); }\nflow = makeL();\nreplace();\n" + narrowedArmRead},
		{"read conditional-assignment-may-skip", narrowedArmTagged + "function run(c: boolean): number {\n\tlet flow: N = makeL();\n\tconst replace = (): void => { flow = makeU(); };\n\treplace();\n\tif (c) { flow = makeL(); }\n\treturn flow.v.length;\n}\nconsole.log(String(run(false)));\n"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()
			truth := runAgreementNode(t, writeAgreementSource(t, "main.ts", probe.source))
			t.Logf("MEASURED %s Node: exit %d stdout %q stderr %.200q", probe.name, truth.code, truth.stdout, truth.stderr)
			t.Logf("MEASURED %s sites %v", probe.name, narrowedArmViewedAt(t, probe.source))
			_, err := lowerSourceAs(t, probe.source, ".ts")
			t.Logf("MEASURED %s .ts: %v", probe.name, err)
			if err == nil {
				classes, observed := narrowedArmLetClasses(t, probe.source)
				t.Logf("MEASURED %s classes %v; %s", probe.name, classes, observed)
			}
			_, err = lowerSourceAs(t, probe.source, ".a")
			t.Logf("MEASURED %s .a: %v", probe.name, err)
		})
	}
}
