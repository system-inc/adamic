package lower

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// overloadCheckStops runs program natively under the sanitizers and on the JavaScript backend, and each
// must stop at exit 70 with stdout before the stop being want and stderr naming the overload's check.
func overloadCheckStops(test *testing.T, source, want string, checks ...string) {
	test.Helper()
	program, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	if lowerSourceAsError != nil {
		test.Fatalf("want it lowered with the call's result check, got %v", lowerSourceAsError)
	}
	directory := test.TempDir()
	binary := filepath.Join(directory, "native")
	if buildError := native.Build(
		native.C(program),
		binary,
		native_runtime.Options{Sanitize: true},
	); buildError != nil {
		test.Fatal(buildError)
	}
	runner, absolutePathError := filepath.Abs("../../tests/oracle/node/node.mjs")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	generated := filepath.Join(directory, "generated.mjs")
	if writeError := os.WriteFile(generated, []byte(javascript.JavaScript(program)), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	for _, command := range []*exec.Cmd{
		exec.Command(binary),
		exec.Command("node", "--disable-warning=ExperimentalWarning", runner, generated),
	} {
		command.Env = append(os.Environ(), "ASAN_OPTIONS=detect_leaks=1", "UBSAN_OPTIONS=halt_on_error=1")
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
		named := true
		for _, check := range checks {
			named = named && strings.Contains(errs.String(), check)
		}
		if code != 70 || out.String() != want || !named {
			test.Fatalf(
				"%s: exit %d stdout %q stderr %q; want 70, %q and %q",
				command.Path,
				code,
				out.String(),
				errs.String(),
				want,
				checks,
			)
		}
	}
}

// tsc's nodeCanBeDecorated (utilities.ts:3471), its first overload promising `true` for a class
// declaration over an implementation that answers boolean, with its body cut to the kind switch.
const overloadLiteralShape = `interface N { readonly kind: number }
interface ClassDeclaration extends N { readonly kind: 263 }
interface ClassExpression extends N { readonly kind: 231 }
function canDecorate(legacy: boolean, node: ClassDeclaration): true;
function canDecorate(legacy: boolean, node: ClassExpression): boolean;
function canDecorate(legacy: boolean, node: N): boolean;
function canDecorate(legacy: boolean, node: N): boolean {
    switch (node.kind) {
        case 263: return BODY;
        case 231: return !legacy;
    }
    return false;
}
const declaration: ClassDeclaration = { kind: 263 };
const expression: ClassExpression = { kind: 231 };
const yes: true = canDecorate(true, declaration);
console.log(String(yes));
console.log(String(canDecorate(true, expression)));
`

// The honest body serves the literal its first overload promises, and agrees with Node natively.
func TestOverloadLiteralResultIsChecked(test *testing.T) {
	test.Parallel()
	program := lowersAndAgreesWithNodeAs(test, strings.Replace(overloadLiteralShape, "BODY", "true", 1), ".ts")
	if code, stdout, stderr := brandedNative(test, program); code != 0 || stdout != "true\nfalse\n" {
		test.Fatalf("native: exit %d, stdout %q, stderr %q; want true and false, as Node prints", code, stdout, stderr)
	}
}

// A body that breaks the first overload's promise stops at the call that resolved to it, before the
// value reaches the `true` slot, on both backends. Mutant: censusOverload accepting the declaration
// without overloadResultCheck's wrap, and this program prints false into a true.
func TestOverloadLiteralResultLieStopsAtTheCall(test *testing.T) {
	test.Parallel()
	overloadCheckStops(
		test,
		strings.Replace(overloadLiteralShape, "BODY", "false", 1),
		"",
		"overload 1 of canDecorate result at ",
		": expected true",
	)
	program, lowerSourceAsError := lowerSourceAs(test, strings.Replace(overloadLiteralShape, "BODY", "false", 1), ".ts")
	if lowerSourceAsError != nil {
		test.Fatal(lowerSourceAsError)
	}
	if counts := program.OverloadResultChecks; counts.Checked != 1 || counts.Erased != 0 {
		test.Fatalf("want the one read result checked, got %+v", counts)
	}
}

// The check follows the promise, not the path: a call resolving to the narrow overload is checked even
// where the second overload's caller would have taken any boolean.
func TestOverloadLiteralResultFollowsThePromise(test *testing.T) {
	test.Parallel()
	source := strings.Replace(overloadLiteralShape, "BODY", "true", 1) +
		"console.log(String(canDecorate(false, { kind: 263 } as ClassDeclaration)));\n"
	lowersAndAgreesWithNodeAs(test, source, ".ts")
}

// A tagged union's member, as tsc's getThisContainer and visitFunctionBody promise one: the result is
// read by its tag, and a lie stops at the call.
const overloadTagShape = `interface Block { readonly kind: 242; readonly statements: number }
interface Arrow { readonly kind: 220; readonly body: number }
type Body = Block | Arrow;
function bodyOf(node: Block): Block;
function bodyOf(node: Body): Body;
function bodyOf(node: Body): Body {
    return PICK;
}
const block: Block = { kind: 242, statements: 3 };
const arrow: Arrow = { kind: 220, body: 4 };
const got = bodyOf(block);
console.log(String(got.statements));
`

func TestOverloadTagResultIsChecked(test *testing.T) {
	test.Parallel()
	program := lowersAndAgreesWithNodeAs(test, strings.Replace(overloadTagShape, "PICK", "node", 1), ".ts")
	if code, stdout, stderr := brandedNative(test, program); code != 0 || stdout != "3\n" {
		test.Fatalf("native: exit %d, stdout %q, stderr %q; want 3, as Node prints", code, stdout, stderr)
	}
}

func TestOverloadTagResultLieStopsAtTheCall(test *testing.T) {
	test.Parallel()
	overloadCheckStops(
		test,
		strings.Replace(overloadTagShape, "PICK", "node.kind === 242 ? arrow : node", 1),
		"",
		"overload 1 of bodyOf result at ",
		": expected Block",
	)
}

// An open numeric tag, as tsc's Node holds kind: SyntaxKind: the tag can't prove the layout, so the
// result is read through the promised member's view from the call on, and the lie is stored in a local
// of the wider type before its read, so a view attached only where the call's value is used directly
// would let it through (Lower's condition).
const overloadOpenTagShape = `const enum Kind { Block = 242, Arrow = 220, Other = 1 }
interface Node { readonly kind: Kind }
interface Block extends Node { readonly kind: Kind.Block; readonly statements: number }
function bodyOf(node: Block): Block;
function bodyOf(node: Node): Node;
function bodyOf(node: Node): Node {
    return PICK;
}
const block: Block = { kind: Kind.Block, statements: 3 };
const liar: Node = { kind: Kind.Block };
const held: Node = bodyOf(block);
if (held.kind === Kind.Block) {
    console.log(String((held as Block).statements));
}
`

func TestOverloadOpenTagResultIsChecked(test *testing.T) {
	test.Parallel()
	lowersAndAgreesWithNodeAs(test, strings.Replace(overloadOpenTagShape, "PICK", "node", 1), ".ts")
}

// The lie under an open tag: the body hands back a Node whose kind says Block but which has no
// statements. The tag matches, so the call's check passes, and the result goes into a union-typed local
// before it's narrowed back to Block and read. Block's view, registered at the call, stops that read on
// both backends.
func TestOverloadOpenTagResultLieStopsAtTheRead(test *testing.T) {
	test.Parallel()
	source := `const enum Kind { Block = 242, Arrow = 220 }
interface Node { readonly kind: Kind }
interface Block extends Node { readonly kind: Kind.Block; readonly statements: number }
interface Arrow extends Node { readonly kind: Kind.Arrow; readonly body: number }
const liar: Node = { kind: Kind.Block };
function bodyOf(node: Block): Block;
function bodyOf(node: Node): Node;
function bodyOf(node: Node): Node {
    return node.kind === Kind.Block ? liar : node;
}
const block: Block = { kind: Kind.Block, statements: 3 };
const wide: Block | Arrow = bodyOf(block);
if (wide.kind === Kind.Block) {
    console.log(String(wide.statements));
}
`
	overloadCheckStops(test, source, "", "statements")
}

// tsc's skipParentheses (utilities.ts:5041): Expression from Node, a branded supertype. The call checks
// that the result is an object, and Expression's view checks every field where it's read.
const overloadBrandedShape = `const enum Kind { Identifier = 80, Paren = 217, Block = 242 }
interface Node { readonly kind: Kind; readonly parent: Node | undefined }
interface Expression extends Node { readonly _expressionBrand: undefined }
interface Identifier extends Expression { readonly kind: Kind.Identifier; readonly text: string }
interface Paren extends Expression { readonly kind: Kind.Paren; readonly expression: Expression }
function isParen(node: Node): node is Paren { return node.kind === Kind.Paren; }
function skip(node: Expression): Expression;
function skip(node: Node): Node;
function skip(node: Node): Node {
    while (isParen(node)) {
        node = node.expression;
    }
    return node;
}
const id: Identifier = { kind: Kind.Identifier, parent: undefined, text: "x", _expressionBrand: undefined };
const paren: Paren = { kind: Kind.Paren, parent: undefined, expression: id, _expressionBrand: undefined };
const inner = skip(paren);
console.log(String(inner.kind));
`

func TestOverloadBrandedResultIsChecked(test *testing.T) {
	test.Parallel()
	lowersAndAgreesWithNodeAs(test, overloadBrandedShape, ".ts")
}

// A nested overload set that captures is called through its closure value (callClosure), a road beside
// censusOverloadResult, so its result is checked there too. Mutant: that road returning its call
// unchecked, and expression's guard panics as a compiler bug.
func TestOverloadNestedResultLieStopsAtTheCall(test *testing.T) {
	test.Parallel()
	source := `function outer(flag: boolean): void {
    function pick(x: number): 1;
    function pick(x: string): number;
    function pick(x: number | string): number {
        return flag ? 1 : 2;
    }
    const one: 1 = pick(0);
    console.log(String(one));
}
outer(true);
outer(false);
`
	overloadCheckStops(test, source, "1\n", "overload 1 of pick result at ", ": expected 1")
}

// A nested overload set that captures nothing, called from a sibling nested function: the sibling
// road (nestedSibling's ir.CallClosure with its Direct target) checks the result as the others do.
func TestOverloadNestedSiblingResultLieStopsAtTheCall(test *testing.T) {
	test.Parallel()
	source := `function outer(): void {
    function pick(x: number): 1;
    function pick(x: string): number;
    function pick(x: number | string): number {
        return x === 0 ? 1 : 2;
    }
    function use(x: number): void {
        const one: 1 = pick(x);
        console.log(String(one));
    }
    use(0);
    use(1);
}
outer();
`
	overloadCheckStops(test, source, "1\n", "overload 1 of pick result at ", ": expected 1")
}

// An overload set read as a value has no call to wrap, so it stops where it's read, as main does: a
// const and a conditional of two sets at "an overloaded function as a value" (expression.go), .bind at
// bind's one-signature stop, and .call refused as an unbound library method read. If any of these stops
// ever lifts, the value's calls need the same check.
func TestOverloadNarrowAsAValueStops(test *testing.T) {
	test.Parallel()
	const set = "function one(x: number): 1;\nfunction one(x: string): number;\nfunction one(x: number | string): number { return 1; }\nfunction two(x: number): 1;\nfunction two(x: string): number;\nfunction two(x: number | string): number { return 1; }\n"
	for _, probe := range []struct{ name, use, stop string }{
		{"const", "const f = one;\nconsole.log(String(f(0)));\n", "an overloaded function as a value"},
		{
			"union of two sets",
			"function choose(flag: boolean): void {\n    const f = flag ? one : two;\n    console.log(String(f(0)));\n}\nchoose(true);\n",
			"an overloaded function as a value",
		},
		{
			"call",
			"console.log(String(one.call(undefined, \"a\")));\n",
			"inherited library member call read as an own field",
		},
		{
			"bind",
			"const bound = one.bind(undefined);\nconsole.log(String(bound(0)));\n",
			"bind without one declared function signature",
		},
		// A nested set passed into a narrower function type: h(0) resolves to h's own signature, never
		// the overload, so nothing would check the 2 that lands in a slot typed 1 (Compiler's must on
		// 19ab1c58). Mutant: nestedReference without overloadSetValueStop, and this lowers. Overload 1
		// is served only per call, by narrowOverload's result check, so lever 1 on #ytagqs5, restated as
		// served outright, must never lift the value stop for it: probe J-y7gs7v1 dropped the stop and
		// this printed 2 on Node and natively. OverloadValueStop's mutant turns it red, lowered.
		{
			"nested into a narrower slot",
			"function apply(h: (x: number) => 1): 1 { return h(0); }\nfunction host(): void {\n    function f(x: number): 1;\n    function f(x: number): number;\n    function f(x: number): number { return x + 2; }\n    const one: 1 = apply(f);\n    console.log(String(one));\n}\nhost();\n",
			"an overloaded function as a value",
		},
		// The same set at module level, held in a const of the narrower type: g(0) resolves to g's own
		// signature, so the 2 would land in a slot typed 1 unchecked (probe J-y7gs7v1 printed false 2 on
		// Node and both natives with the stop dropped). Adamic's ruling on #ytagqs5 keeps it refused,
		// word for word, so lever 1, restated as served outright, never lifts the value stop for an
		// overload served per call. OverloadValueStop's mutant turns it red, lowered. The stop guards a
		// road tsc takes, not a hypothetical one: with it dropped, visitorPublic.ts:400's unit lowers
		// (J-82fbxgn), its call at :402 through a NodesVisitor parameter resolving to the interface's
		// signature, so Adamic.md#classes.overload-result-certificate's entry check and visitNodes' certificate
		// conditions are never asked. It stays until the NodesVisitor value road is built and attacked.
		{
			"module const into a narrower slot",
			"function f(x: number): 1;\nfunction f(x: number): number;\nfunction f(x: number): number { return x + 2; }\nconst g: (x: number) => 1 = f;\nconst held: 1 = g(0);\nconsole.log(String(held === 1) + \" \" + String(held));\n",
			"main.ts:10:29: stage 0 can't lower an overloaded function as a value yet",
		},
		{
			"nested in a shorthand",
			"function apply(h: (x: number) => 1): 1 { return h(0); }\nfunction host(): void {\n    function f(x: number): 1;\n    function f(x: number): number;\n    function f(x: number): number { return x + 2; }\n    const o = { f };\n    const one: 1 = apply(o.f);\n    console.log(String(one));\n}\nhost();\n",
			"an overloaded function as a value",
		},
		{
			"nested in a const",
			"function host(): void {\n    function f(x: number): 1;\n    function f(x: string): number;\n    function f(x: number | string): number { return 1; }\n    const g = f;\n    console.log(String(g(0)));\n}\nhost();\n",
			"an overloaded function as a value",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, set+probe.use, ".ts")
			if lowerSourceAsError == nil || !strings.Contains(lowerSourceAsError.Error(), probe.stop) {
				test.Fatalf(
					"want the stop %q where the overload set is read as a value, got %v",
					probe.stop,
					lowerSourceAsError,
				)
			}
		})
	}
}

// A result no read reaches is erased and counted, never checked (Adamic's ruling on #z5d0jye, reading
// :127 as :146 and :137 do): a call statement, a comma's left side and a void operand each run the lying
// body and agree with Node, and the program counts three erasures and no check. Mutant: the erasure
// dropped, and each stops at exit 70 where Node prints.
func TestOverloadDiscardedResultIsErased(test *testing.T) {
	test.Parallel()
	source := strings.Replace(overloadLiteralShape, "BODY", "false", 1)
	source = source[:strings.Index(source, "const yes")] + `canDecorate(true, declaration);
const after = (canDecorate(true, declaration), 2);
void canDecorate(true, declaration);
console.log(String(after));
`
	program := lowersAndAgreesWithNodeAs(test, source, ".ts")
	if code, stdout, stderr := brandedNative(test, program); code != 0 || stdout != "2\n" {
		test.Fatalf("native: exit %d, stdout %q, stderr %q; want 2, as Node prints", code, stdout, stderr)
	}
	if counts := program.OverloadResultChecks; counts.Erased != 3 || counts.Checked != 0 {
		test.Fatalf("want 3 results erased and none checked, got %+v", counts)
	}
}

// A discarded result is released as what the implementation hands back, never as what the overload
// promises (Adamic's condition): the overload promises a Box, the implementation returns a union holding
// a number and undefined, and the lying call statement's number is released as that union, natively under
// the sanitizers. The road that would read it as the overload's type is censusOverloadFit, which never
// converts a union into an object: it refuses. Mutant: the discarded result fitted to the overload's
// representation, as a read result is, and this program stops at "an overload result requiring another
// representation" (a narrowing of the discarded value instead survives, since nothing reads it).
func TestOverloadDiscardedResultKeepsTheImplementationsRepresentation(test *testing.T) {
	test.Parallel()
	source := `interface Box { readonly kind: "box"; readonly size: number }
function pick(x: 0): Box;
function pick(x: number): Box | number | undefined;
function pick(x: number): Box | number | undefined {
    if (x === 0) {
        return 7;
    }
    return x === 1 ? undefined : { kind: "box", size: x };
}
pick(0);
pick(1);
console.log("done");
`
	program := lowersAndAgreesWithNodeAs(test, source, ".ts")
	if code, stdout, stderr := brandedNative(test, program); code != 0 || stdout != "done\n" {
		test.Fatalf("native: exit %d, stdout %q, stderr %q; want done, as Node prints", code, stdout, stderr)
	}
	if counts := program.OverloadResultChecks; counts.Erased != 1 {
		test.Fatalf("want overload 1's discarded result erased once, got %+v", counts)
	}
}

// A tagged template resolves to an overload as a call does (Language's road). Stage 0 lowers no tag but
// String.raw, so a narrow overload used as a tag stops before any result exists; when tags lower, the
// guard in expression keys on the tagged template too, so it must take overloadResultCheck's road.
func TestOverloadNarrowTagStops(test *testing.T) {
	test.Parallel()
	source := "function tag(strings: TemplateStringsArray): 1;\nfunction tag(strings: TemplateStringsArray, ...values: number[]): number;\nfunction tag(strings: TemplateStringsArray, ...values: number[]): number { return 2; }\nconst one: 1 = tag`a`;\nconsole.log(String(one));\n"
	_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	var notYet *NotYet
	var refused *Refused
	if !errors.As(lowerSourceAsError, &notYet) && !errors.As(lowerSourceAsError, &refused) {
		test.Fatalf("want a stop at the tagged template, got %v", lowerSourceAsError)
	}
	test.Logf("tagged template stops: %v", lowerSourceAsError)
}

// In .a the narrow overload stays refused at its declaration: a .a file never holds a hidden check.
func TestOverloadNarrowResultStaysRefusedInA(test *testing.T) {
	test.Parallel()
	_, lowerSourceAsError := lowerSourceAs(test, strings.Replace(overloadLiteralShape, "BODY", "true", 1), ".a")
	var refused *Refused
	if !errors.As(lowerSourceAsError, &refused) || !strings.Contains(
		refused.What,
		"overload 1 of canDecorate result true cannot be served by implementation result boolean",
	) {
		test.Fatalf("want overload 1 refused at its declaration, got %v", lowerSourceAsError)
	}
}

// A promise the call can't check stays refused at the declaration (Adamic.md#classes.overload-signatures-erased): an
// array's elements, as tsc's filter promises U[], and an untagged interface subtype, as createBuilderProgram promises
// one.
func TestOverloadUncheckableResultStaysRefused(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source, what string }{
		{
			"array elements",
			"interface A { readonly kind: 1 }\ninterface B { readonly kind: 2 }\nfunction keep(xs: readonly A[]): A[];\nfunction keep(xs: readonly (A | B)[]): (A | B)[];\nfunction keep(xs: readonly (A | B)[]): (A | B)[] { return [...xs]; }\nconsole.log(String(keep([{ kind: 1 }]).length));\n",
			"overload 1 of keep result A[] cannot be served",
		},
		{
			"untagged subtype",
			"interface P { run(): number }\ninterface Q extends P { more(): number }\nfunction make(full: true): Q;\nfunction make(full: boolean): P;\nfunction make(full: boolean): P { return { run: () => 1 }; }\nconsole.log(String(make(true).run()));\n",
			"overload 1 of make result Q cannot be served",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, probe.source, ".ts")
			var refused *Refused
			if !errors.As(lowerSourceAsError, &refused) || !strings.Contains(refused.What, probe.what) {
				test.Fatalf("want %q, got %v", probe.what, lowerSourceAsError)
			}
		})
	}
}
