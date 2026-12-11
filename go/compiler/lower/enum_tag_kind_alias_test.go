package lower

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/load"
)

// #s8gy89r U7: a switch over a const alias of the reference's field is that field's switch. Each
// program uses kindPredicateTypes, whose F is a one-member enum, so A's flag is an open tag B lacks
// and every narrowed read of N reaches the walk of enum_tag_walk.go.
const kindAliasValues = "const a: A = { kind: K.A, flag: F.X, a: 1 };\nconst b: B = { kind: K.B, b: 'x' };\n"

// kindAliasRecognized asks kindAliasField directly of the last switch over kind in source, with the
// reference the first n.a read inside it, so no later lowering stop can hide the recognizer's answer.
func kindAliasRecognized(test *testing.T, source string) string {
	test.Helper()
	lowering, statements := enumGuardProof(test, source)
	var statement *ast.Node
	var reference *ast.Node
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindSwitchStatement {
			if switched := ast.SkipParentheses(
				node.AsSwitchStatement().Expression,
			); switched.Kind == ast.KindIdentifier && switched.Text() == "kind" {
				statement, reference = node, nil
			}
		}
		if statement != nil &&
			reference == nil &&
			node.Kind == ast.KindPropertyAccessExpression &&
			node.Name().Text() == "a" &&
			node.Expression().Kind == ast.KindIdentifier &&
			node.Pos() >= statement.Pos() &&
			node.End() <= statement.End() {
			reference = node.Expression()
		}
		node.ForEachChild(visit)
		return false
	}
	for _, statement := range statements {
		visit(statement)
	}
	if statement == nil || reference == nil {
		test.Fatal("missing alias switch or its read")
	}
	walk := &enumTagWalk{
		lowering:   lowering,
		reference:  reference,
		seen:       map[*ast.FlowNode]bool{},
		firstProof: -1,
		exempt:     map[*ast.Node]bool{},
	}
	return walk.kindAliasField(statement)
}

// tsc's checkExpressionWorker in miniature: the alias, an unrelated call in a switch over it, then the
// switch whose cases read the narrowed node. .ts and .a both lower it and agree with Node.
func TestKindAliasWorkerAgreesWithNode(test *testing.T) {
	test.Parallel()
	const source = kindPredicateTypes + `let checks = 0;
function cancelled(): void { checks++; }
function check(n: N, token: boolean): string {
 const kind = n.kind;
 if (token) { switch (kind) { case K.A: cancelled(); } }
 switch (kind) { case K.A: return ` + "`a ${n.a + 1}`; default: return `b ${n.b}`;" + ` }
}
` + kindAliasValues + "console.log(check(a, true)); console.log(check(b, true)); console.log(String(checks));\n"
	if field := kindAliasRecognized(test, source); field != "kind" {
		test.Fatalf("kind-alias worker: recognized %q", field)
	}
	for _, extension := range []string{".ts", ".a"} {
		test.Run(extension, func(test *testing.T) {
			test.Parallel()
			program := lowersAndAgreesWithNodeAs(test, source, extension)
			if code, out, errs := brandedNative(test, program); code != 0 || out != "a 2\nb x\n1\n" {
				test.Fatalf("kind-alias worker %s: exit=%d stdout=%q stderr=%q", extension, code, out, errs)
			}
		})
	}
}

// Each row keeps the walk's answer of main: the recognizer reads no field, and a row the checker
// narrows by its alias stays refused as family 1. The checker narrows nothing by a let alias or by
// another reference's alias (TestKindAliasCheckerIgnoresLetAndOtherReference), so those two rows read
// n.a under their own comparison, which proves it on main and here alike.
func TestKindAliasFallbacksKeepFamilyOne(test *testing.T) {
	test.Parallel()
	const getters = `enum K { A = 1, B = 2 }
enum F { X = 1 }
class GA { get kind(): K.A { return K.A; } readonly flag: F = F.X; readonly a: number = 1 }
class GB { get kind(): K.B { return K.B; } readonly b: string = 'x' }
type N = GA | GB;
const a = new GA();
const b = new GB();
`
	const cases = "switch (kind) { case K.A: return `a ${n.a}`; default: return 'b'; }"
	for _, testCase := range []struct{ name, source, node string }{
		{
			"let",
			kindPredicateTypes +
				kindAliasValues +
				"function show(n: N): string { let kind = n.kind; switch (kind) { case K.A: return n.kind === K.A ? `a ${n.a}` : 'x'; default: return 'b'; } }\nconsole.log(show(a));\n",
			"a 1\n",
		},
		{"after", kindPredicateTypes +
			kindAliasValues +
			"function show(n: N): string { const read = (): string => { " +
			cases +
			" }; const kind = n.kind; return read(); }\nconsole.log(show(a));\n", ""},
		{"other_function", kindPredicateTypes +
			kindAliasValues +
			"function show(n: N): string { const kind = n.kind; const read = (): string => { " +
			cases +
			" }; return read(); }\nconsole.log(show(a));\n", ""},
		{
			"loop",
			kindPredicateTypes +
				kindAliasValues +
				"function show(n: N, m: N): string { const kind = n.kind; let out = ''; for (let i = 0; i < 2; i++) { switch (kind) { case K.A: out += `a ${n.a};`; } n = m; } return out; }\nconsole.log(show(a, b));\n",
			"",
		},
		{
			"other_reference",
			kindPredicateTypes +
				kindAliasValues +
				"function show(n: N, m: N): string { const kind = m.kind; switch (kind) { case K.A: return n.kind === K.A ? `a ${n.a}` : 'x'; default: return 'b'; } }\nconsole.log(show(a, a));\n",
			"a 1\n",
		},
		{"getter", getters +
			"function show(n: N): string { const kind = n.kind; " +
			cases +
			" }\nconsole.log(show(a)); console.log(show(b));\n", ""},
		{"assigned", kindPredicateTypes +
			kindAliasValues +
			"function show(n: N, m: N): string { const kind = n.kind; n = m; " +
			cases +
			" }\nconsole.log(show(a, b));\n", ""},
		{"destructured", kindPredicateTypes +
			kindAliasValues +
			"function show(n: N, m: N): string { const kind = n.kind; [n] = [m]; " +
			cases +
			" }\nconsole.log(show(a, b));\n", ""},
		{"shorthand", kindPredicateTypes +
			kindAliasValues +
			"function show(n: N, m: N): string { const kind = n.kind; ({ n } = { n: m }); " +
			cases +
			" }\nconsole.log(show(a, b));\n", ""},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			if field := kindAliasRecognized(test, testCase.source); field != "" {
				test.Fatalf("kind-alias fallback %s was recognized as %q", testCase.name, field)
			}
			if testCase.node != "" {
				program := lowersAndAgreesWithNodeAs(test, testCase.source, ".ts")
				if code, out, errs := brandedNative(test, program); code != 0 || out != testCase.node {
					test.Fatalf(
						"kind-alias %s own comparison: exit=%d stdout=%q stderr=%q",
						testCase.name,
						code,
						out,
						errs,
					)
				}
				return
			}
			_, lowerSourceAsError := lowerSourceAs(test, testCase.source, ".a")
			var refused *Refused
			if !errors.As(lowerSourceAsError, &refused) || refused.What != kindPredicateRefusal {
				test.Fatalf("kind-alias fallback %s must keep family 1: %v", testCase.name, lowerSourceAsError)
			}
		})
	}
}

// The checker itself narrows nothing by a let alias or by an alias of another reference
// (getCandidateDiscriminantPropertyAccess asks for a const whose initializer reads the reference), so a
// read only those could narrow never type-checks and never reaches the walk.
func TestKindAliasCheckerIgnoresLetAndOtherReference(test *testing.T) {
	test.Parallel()
	for _, testCase := range []struct{ name, show string }{
		{
			"let",
			"function show(n: N): string { let kind = n.kind; switch (kind) { case K.A: return `a ${n.a}`; default: return 'b'; } }\n",
		},
		{
			"other_reference",
			"function show(n: N, m: N): string { const kind = m.kind; switch (kind) { case K.A: return `a ${n.a}`; default: return 'b'; } }\n",
		},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			_, loadError := load.Load([]string{writeAgreementSource(test, "main.ts", kindPredicateTypes+testCase.show)})
			if loadError == nil ||
				!strings.Contains(loadError.Error(), "error TS2339: Property 'a' does not exist on type 'N'.") {
				test.Fatalf("kind-alias %s: the checker narrowed by it: %v", testCase.name, loadError)
			}
		})
	}
}

// Rule 3350 still judges every read: a module-level let written by a function called between the alias
// and the read is the narrowed-arm floor's, as it is under a direct switch, though the alias itself is
// recognized. In .ts the read goes through A's checked view (#qjcwp8v), so the stale B stops loudly at
// current.a on every backend where Node prints a undefined; in .a it's refused in 3350's words.
func TestKindAliasKeepsRule3350(test *testing.T) {
	test.Parallel()
	const prefix = kindPredicateTypes +
		kindAliasValues +
		"function first(): N { return a; }\nlet current: N = first();\nfunction swap(): void { current = b; }\n"
	source := prefix +
		"function show(): string { const kind = current.kind; swap(); switch (kind) { case K.A: return `a ${current.a}`; default: return 'b'; } }\nconsole.log(show());\n"
	if observed := runAgreementNode(
		test,
		writeAgreementSource(test, "main.ts", source),
	); observed.code != 0 || string(observed.stdout) != "a undefined\n" {
		test.Fatalf("kind-alias 3350 Node: %+v", observed)
	}
	if field := kindAliasRecognized(test, source); field != "kind" {
		test.Fatalf("kind-alias 3350 row: recognized %q", field)
	}
	classes, observed := narrowedArmLetClasses(test, source)
	for backend, class := range classes {
		if class != "STOP" {
			test.Fatalf(
				"kind-alias rule 3350: want the checked read to stop on every backend, got %s on %s; %s",
				class,
				backend,
				observed,
			)
		}
	}
	kindAliasRefusedIn3350Words(
		test,
		source,
		"a read of current narrowed to A where a call may have rewritten it (current is assigned inside swap)",
	)
}

// kindAliasRefusedIn3350Words fails t unless source, lowered as .a, is refused by the narrowed-arm floor in what's
// words.
func kindAliasRefusedIn3350Words(test *testing.T, source, what string) {
	test.Helper()
	_, lowerSourceAsError := lowerSourceAs(test, source, ".a")
	want := ": Adamic 0.1 refuses " +
		what +
		": the narrowing is kept across the call, which nothing proves leaves it holding; " +
		narrowedArmBindingFix
	var refused *Refused
	if !errors.As(lowerSourceAsError, &refused) || !strings.HasSuffix(lowerSourceAsError.Error(), want) {
		test.Fatalf("kind-alias rule 3350 in .a: got %v, want a refusal ending %q", lowerSourceAsError, want)
	}
}

// A closure that rebinds the reference, called between the alias and the switch: no name in that range
// writes it, so the alias is recognized, and tsc narrows the reference by the switch. Language's a01
// declares the closure in a parameter default, and Node throws reading .a of the B; Optimizer's two
// declare it before the alias, over a parameter and over a let. Over kindPredicateTypes' open tag
// (default_parameter, parameter_open, let_open) each read reaches the walk; over the closed NA | NB
// (parameter, let) only 3350 is asked. Rule 3350 alone holds each: in .ts through the narrowed member's
// checked view (#qjcwp8v), so each stale read stops loudly at node.a on every backend, and in .a refused in
// 3350's words. The never-rebound control lowers and prints yes natively.
func TestKindAliasClosureRebindKeepsRule3350(test *testing.T) {
	test.Parallel()
	const types = `enum K { A = 1, B = 2, C = 3 }
interface Node { readonly kind: K }
interface NA extends Node { readonly kind: K.A; readonly a: string }
interface NB extends Node { readonly kind: K.B; readonly b: number }
const na: NA = { kind: K.A, a: 'yes' };
const nb: NB = { kind: K.B, b: 7 };
`
	const body = "const kind = node.kind; reset(); switch (kind) { case K.A: return node.a; default: return 'x'; } }\nconsole.log(f(na, nb));\n"
	const openBody = "const kind = node.kind; reset(); switch (kind) { case K.A: return node.a.toFixed(0); default: return 'other'; } }\nconsole.log(show(a, b));\n"
	for _, testCase := range []struct{ name, source, node, stop string }{
		{
			"default_parameter",
			kindPredicateTypes +
				kindAliasValues +
				"function show(node: N, swap = (): void => { node = b; }): string { const kind = node.kind; swap(); switch (kind) { case K.A: return node.a.toFixed(0); default: return 'other'; } }\nconsole.log(show(a));\n",
			"TypeError",
			"a read of node narrowed to A where a call may have rewritten it (node is assigned inside a function)",
		},
		{
			"parameter",
			types +
				"function f(node: NA | NB, other: NA | NB): string { const reset = () => { node = other; }; " +
				body,
			"undefined\n",
			"a read of node narrowed to NA where a call may have rewritten it (node is assigned inside a function)",
		},
		{
			"let",
			types +
				"function f(start: NA | NB, other: NA | NB): string { let node = start; const reset = () " +
				"=> { node = other; }; " +
				body,
			"undefined\n",
			"a read of node narrowed to NA where a call may have rewritten it (node is assigned inside a function)",
		},
		{
			"parameter_open",
			kindPredicateTypes +
				kindAliasValues +
				"function show(node: N, other: N): string { const reset = (): void => { node = other; }; " +
				openBody,
			"TypeError",
			"a read of node narrowed to A where a call may have rewritten it (node is assigned inside a function)",
		},
		{
			"let_open",
			kindPredicateTypes +
				kindAliasValues +
				"function show(start: N, other: N): string { let node = start; const reset = (): void " +
				"=> { node = other; }; " +
				openBody,
			"TypeError",
			"a read of node narrowed to A where a call may have rewritten it (node is assigned inside a function)",
		},
		{
			"control",
			types +
				"function f(node: NA | NB): string { const kind = node.kind; switch (kind) { case K.A: return node.a; default: return 'x'; } }\nconsole.log(f(na));\n",
			"yes\n",
			"",
		},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			observed := runAgreementNode(test, writeAgreementSource(test, "main.ts", testCase.source))
			if testCase.node == "TypeError" && (observed.code == 0 || !strings.Contains(
				string(observed.stderr),
				"TypeError",
			)) || testCase.node != "TypeError" && (observed.code != 0 || string(observed.stdout) != testCase.node) {
				test.Fatalf("kind-alias closure rebind %s Node: %+v", testCase.name, observed)
			}
			if field := kindAliasRecognized(test, testCase.source); field != "kind" {
				test.Fatalf("kind-alias closure rebind %s: recognized %q", testCase.name, field)
			}
			for _, extension := range []string{".ts", ".a"} {
				if testCase.stop == "" {
					program := lowersAndAgreesWithNodeAs(test, testCase.source, extension)
					if code, out, errs := brandedNative(test, program); code != 0 || out != "yes\n" {
						test.Fatalf(
							"kind-alias closure rebind control %s native: exit=%d stdout=%q stderr=%q",
							extension,
							code,
							out,
							errs,
						)
					}
					continue
				}
				if extension == ".a" {
					kindAliasRefusedIn3350Words(test, testCase.source, testCase.stop)
					continue
				}
				classes, observed := narrowedArmLetClasses(test, testCase.source)
				for backend, class := range classes {
					if class != "STOP" {
						test.Fatalf(
							"kind-alias closure rebind %s rule 3350: want the checked read to stop on every backend, got %s on %s; %s",
							testCase.name,
							class,
							backend,
							observed,
						)
					}
				}
			}
		})
	}
}

// Platforms' premise pin. kindAliasRewritten guards the reference's binding, never the saved tag, so a
// write to node.kind between the alias and the switch would leave the alias stale. No program makes that
// write without a view whose tag is wider than the member's literal and writable: over a readonly tag,
// the readonly field made writable is refused at the call that hands node over (family 4), and a
// mutable tag seen as wider is family 3's. If either rule is ever narrowed, the alias road opens here first.
func TestKindAliasTagWriteThroughWiderViewIsRefused(test *testing.T) {
	test.Parallel()
	const show = "function retag(target: { kind: K }): void { target.kind = K.B; }\nfunction show(node: N): string {\nconst kind = node.kind;\nretag(node);\nswitch (kind) { case K.A: return node.a.toFixed(0); default: return 'other'; } }\nconsole.log(show(a));\n"
	source := kindPredicateTypes + kindAliasValues + show
	line := strconv.Itoa(strings.Count(source[:strings.Index(source, "retag(node);")], "\n") + 1)
	for _, extension := range []string{".ts", ".a"} {
		test.Run(extension, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, source, extension)
			var refused *Refused
			if !errors.As(lowerSourceAsError, &refused) ||
				!strings.Contains(refused.What, "seen as { kind: K; }, whose readonly field kind becomes writable") ||
				!strings.Contains(refused.Where, ":"+line+":") {
				test.Fatalf(
					"kind-alias tag write %s: want the readonly-made-writable refusal at the retag call on line %s, got %v",
					extension,
					line,
					lowerSourceAsError,
				)
			}
		})
	}
}
