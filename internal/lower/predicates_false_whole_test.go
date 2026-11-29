package lower

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/load"
)

const falseWholePrelude = `enum K { Block, A, ObjectLiteral, Doc, Tight, Variables, Comma }
interface Node { readonly kind: K }
interface Expression extends Node { readonly _expressionBrand: undefined }
interface Block extends Node { readonly kind: K.Block; readonly statements: readonly Node[] }
type ConciseBody = Block | Expression;
function isBlock(n: Node): n is Block { return n.kind === K.Block; }
function createExpression(kind: K): Expression { return { kind, _expressionBrand: undefined }; }
const block: Block = { kind: K.Block, statements: [createExpression(K.A)] };
const expr = createExpression(K.A);
`

func TestCheckedPredicateFalseWholeTscShapes(t *testing.T) {
	t.Parallel()
	for _, probe := range []struct{ name, source, stdout string }{
		{"nodeConverters", `function createReturnStatement(value: Expression): Block {
    console.log("create return");
    return {kind: K.Block, statements: [value]};
}
function setTextRange(value: Block, source: Node): Block {
    console.log("set range");
    return value;
}
function convert(node: ConciseBody): Block {
    if (isBlock(node)) return node;
    const returnStatement = createReturnStatement(node);
    return setTextRange(returnStatement, node);
}
console.log(String(convert(block).statements.length));
console.log(String(convert(expr).statements.length));
`, "1\ncreate return\nset range\n1\n"},
		{"parenthesizerRules", `interface CommaSequence extends Expression { readonly kind: K.Comma }
function isCommaSequence(value: Node): value is CommaSequence { return value.kind === K.Comma; }
function getLeftmostExpression(value: Expression, stop: boolean): Expression { return value; }
function createParenthesizedExpression(value: Expression): Expression {
    console.log("parenthesize");
    return value;
}
function setTextRange(value: Expression, source: Node): Expression { return value; }
function parenthesize(body: ConciseBody): ConciseBody {
    if (!isBlock(body) && (isCommaSequence(body) || getLeftmostExpression(body, false).kind === K.ObjectLiteral)) {
        return setTextRange(createParenthesizedExpression(body), body);
    }
    return body;
}
console.log(String(parenthesize(block) === block));
console.log(String(parenthesize(expr) === expr));
const objectLiteral = createExpression(K.ObjectLiteral);
console.log(String(parenthesize(objectLiteral) === objectLiteral));
`, "true\ntrue\nparenthesize\ntrue\n"},
		{"utilities", `interface VariableDeclarationList extends Node { readonly kind: K.Variables; readonly count: number }
type ForInitializer = VariableDeclarationList | Expression;
function isVariableDeclarationList(n: Node): n is VariableDeclarationList { return n.kind === K.Variables; }
function createAssignment(node: Expression, value: Expression): Expression {
    console.log("assign");
    return value;
}
function initialize(node: ForInitializer, boundValue: Expression): Node {
    if (isVariableDeclarationList(node)) {
        console.log(String(node.count));
        return node;
    } else {
        return createAssignment(node, boundValue);
    }
}
const variables: VariableDeclarationList = {kind: K.Variables, count: 2};
initialize(variables, expr);
initialize(expr, expr);
`, "2\nassign\n"},
		{"wholeValues", `function forward(body: ConciseBody): Expression {
    if (isBlock(body)) return createExpression(K.A);
    const saved: Expression = (body);
    let assigned: Expression = saved;
    assigned = body;
    let fallback: Expression | undefined = undefined;
    fallback ??= body;
    const expressions: readonly Expression[] = [body];
    console.log(String(body === assigned));
    console.log(String(body !== fallback));
    console.log(String(expressions[0] === saved));
    return body;
}
console.log(String(forward(expr) === expr));
`, "true\nfalse\ntrue\ntrue\n"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()
			program := lowersAndAgreesWithNodeAs(t, falseWholePrelude+probe.source, ".ts")
			if code, stdout, stderr := brandedNative(t, program); code != 0 || stdout != probe.stdout || stderr != "" {
				t.Fatalf("native: exit %d, stdout %q, stderr %q; want %q as on Node", code, stdout, stderr, probe.stdout)
			}
		})
	}
}

func TestCheckedPredicateFalseWholeLie(t *testing.T) {
	t.Parallel()
	source := falseWholePrelude + `function isBlockLie(n: Node): n is Block { return false; }
function isStatementLike(n: Node): n is Block { return n.kind === K.Block; }
function inspect(value: Expression): number {
    if (isStatementLike(value)) return value.statements.length;
    return 0;
}
function forward(body: ConciseBody): number {
    if (isBlockLie(body)) return 0;
    return inspect(body);
}
console.log(String(forward(block)));
`
	path := writeAgreementSource(t, "main.ts", source)
	want := runAgreementNode(t, path)
	if want.code != 0 || string(want.stdout) != "1\n" || len(want.stderr) != 0 {
		t.Fatalf("source Node: %+v", want)
	}
	program := lowerAgreementEntry(t, path)
	generated := filepath.Join(t.TempDir(), "generated.mjs")
	if err := os.WriteFile(generated, []byte(javascript.JavaScript(program)), 0o644); err != nil {
		t.Fatal(err)
	}
	js := runAgreementNode(t, generated)
	code, stdout, stderr := brandedNative(t, program)
	for backend, got := range map[string]nodeObservation{
		"JavaScript": js,
		"native":     {code: code, stdout: []byte(stdout), stderr: []byte(stderr)},
	} {
		t.Logf("%s: exit %d, stdout %q, stderr %q", backend, got.code, got.stdout, got.stderr)
		if got.code == 70 && len(got.stdout) == 0 && strings.Contains(string(got.stderr), "predicate isStatementLike") && strings.Contains(string(got.stderr), "true branch") {
			continue
		}
		if got.code != want.code || string(got.stdout) != string(want.stdout) || len(got.stderr) != 0 {
			t.Errorf("%s: exit %d, stdout %q, stderr %q; want Node's output or the checked true-side stop", backend, got.code, got.stdout, got.stderr)
		}
	}
}

func TestCheckedPredicateFalseWholeKeepsStop(t *testing.T) {
	t.Parallel()
	for _, probe := range []struct{ name, source string }{
		{"propertyRead", `interface StatementsExpression extends Expression { readonly statements: readonly Node[] }
function use(body: Block | StatementsExpression): number {
    if (isBlock(body)) return 0;
    return body.statements.length;
}
console.log(String(use(block)));
`},
		{"missingField", `interface Tag extends Node { tagName: string }
interface Doc extends Node { readonly kind: K.Doc }
function isDoc(n: Node): n is Doc { return n.kind === K.Doc; }
function accept(tag: Tag): void {}
function use(value: Tag | Doc): void {
    if (isDoc(value)) return;
    accept(value);
}
const doc: Doc = { kind: K.Doc };
use(doc);
`},
		{"closedKind", `interface Closed extends Node { readonly kind: K.Block }
interface AlsoClosed extends Closed { readonly _alsoClosed: undefined }
function isAlsoClosed(n: Node): n is AlsoClosed { return false; }
function accept(value: Closed): void {}
function use(value: Closed | AlsoClosed): void {
    if (isAlsoClosed(value)) return;
    accept(value);
}
const closed: Closed = { kind: K.Block };
use(closed);
`},
		{"closedUnion", `interface Closed extends Node { readonly kind: K.Block; readonly _closed: undefined }
interface Other extends Node { readonly kind: K.Block; readonly _other: undefined }
interface Excluded extends Node { readonly kind: K.Block; readonly _excluded: undefined }
function isExcluded(n: Node): n is Excluded { return false; }
function accept(value: Closed | Other): void {}
function use(value: Excluded | Closed | Other): void {
    if (isExcluded(value)) return;
    accept(value);
}
const closed: Closed = {kind: K.Block, _closed: undefined};
use(closed);
`},
		{"indexSignature", `interface Indexed extends Expression { readonly [key: string]: unknown }
function accept(value: Indexed): void {}
function use(value: Block | Indexed): void {
    if (isBlock(value)) return;
    accept(value);
}
use(block);
Object.keys(block);
`},
		{"unionMemberIndexSignature", `interface Indexed extends Expression { readonly [key: string]: unknown }
interface Other extends Node { readonly _other: undefined }
function accept(value: Indexed | Other): void {}
function use(value: Block | Indexed | Other): void {
    if (isBlock(value)) return;
    accept(value);
}
use(block);
Object.keys(block);
`},
		{"capture", `function accept(value: Expression): void {}
function use(body: ConciseBody): void {
    if (isBlock(body)) return;
    const captured = (): void => { accept(body); };
    captured();
}
use(block);
`},
		{"writableField", `interface Wide extends Node { mode: K }
interface Tight extends Node { readonly kind: K.Tight; mode: K.A }
function isTight(n: Node): n is Tight { return n.kind === K.Tight; }
function accept(value: Wide): void {}
function use(value: Tight | Wide): void {
    if (isTight(value)) return;
    accept(value);
}
const wide: Wide = { kind: K.A, mode: K.A };
use(wide);
`},
	} {
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()
			_, err := lowerSourceAs(t, falseWholePrelude+probe.source, ".ts")
			var pending *NotYet
			if !errors.As(err, &pending) || !strings.Contains(err.Error(), "checked predicate membership over an open tag domain") {
				t.Fatalf("want NotYet over an open tag domain, got %v", err)
			}
		})
	}
}

// A callable can share every listed property with the incoming object members,
// but a closure and a mixed union do not pass a bare object reference.
func TestCheckedPredicateFalseWholeRequiresObjectStorage(t *testing.T) {
	t.Parallel()
	source := falseWholePrelude + `interface Callable extends Node { (): void }
function use(value: Block | Callable): void {
    if (isBlock(value)) return;
    const whole: Callable = value;
}
`
	l, call := falseWholeFixture(t, source)
	if l.checkedPredicateFalseWhole(call, 0) {
		t.Fatal("a callable remainder is held as a closure, so the false check must stay")
	}
}

func TestCheckedPredicateFalseWholeUnionRemainder(t *testing.T) {
	t.Parallel()
	source := falseWholePrelude + `interface Other extends Node { readonly _other: undefined }
function accept(value: Expression | Other): string { return "forwarded"; }
function use(value: Block | Expression | Other): string {
    if (isBlock(value)) return "block";
    return accept(value);
}
console.log(use(block));
console.log(use(expr));
`
	program := lowersAndAgreesWithNodeAs(t, source, ".ts")
	if code, stdout, stderr := brandedNative(t, program); code != 0 || stdout != "block\nforwarded\n" || stderr != "" {
		t.Fatalf("native: exit %d stdout %q stderr %q", code, stdout, stderr)
	}
}

// The production representation boxes a union with a closure member. Simulate
// a future representation that reports a bare object for that union to isolate
// the member check from the existing check of the union as a whole.
func TestCheckedPredicateFalseWholeUnionMemberStorage(t *testing.T) {
	t.Parallel()
	source := falseWholePrelude + `interface Callable extends Node { (): void }
function use(value: Block | Expression | Callable): void {
    if (isBlock(value)) return;
    const whole: Expression | Callable = value;
}
`
	l, call := falseWholeFixture(t, source)
	arg := call.Arguments.Nodes[0]
	incoming := l.checker.GetTypeAtLocation(arg)
	remainder := l.checkedPredicateFalseType(call, arg, incoming)
	if incoming.Flags()&checker.TypeFlagsUnion == 0 || remainder.Flags()&checker.TypeFlagsUnion == 0 {
		t.Fatal("want union types before and after the false condition")
	}
	if l.checkedPredicateWholeRemainder(incoming, remainder, l.representation) {
		t.Fatal("a mixed object and closure union must keep the false check")
	}
	objectUnion := func(value *checker.Type) (ir.Type, bool) {
		if value == incoming || value == remainder {
			return ir.Object, true
		}
		return l.representation(value)
	}
	if l.checkedPredicateWholeRemainder(incoming, remainder, objectUnion) {
		t.Fatal("the callable member must keep the false check even when the union is reported as an object")
	}
}

func falseWholeFixture(t *testing.T, source string) (*lowering, *ast.CallExpression) {
	t.Helper()
	loaded, err := load.Load([]string{writeAgreementSource(t, "main.ts", source)})
	if err != nil {
		t.Fatal(err)
	}
	file := loaded.Files()[0]
	c, release := loaded.Checker(context.Background(), file)
	t.Cleanup(release)
	l := &lowering{program: loaded, checker: c, result: &ir.Program{}}
	var call *ast.CallExpression
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindCallExpression && node.Expression().Kind == ast.KindIdentifier && node.Expression().Text() == "isBlock" {
			call = node.AsCallExpression()
			return true
		}
		return node.ForEachChild(visit)
	}
	file.AsNode().ForEachChild(visit)
	if call == nil {
		t.Fatal("missing isBlock call")
	}
	return l, call
}

func TestCheckedPredicateFalseWholeUnionRead(t *testing.T) {
	t.Parallel()
	const prelude = `enum K { X, O, C }
interface Node { readonly kind: K; readonly mode: 0 | 1 }
interface X extends Node { readonly kind: K.X }
interface O extends Node { readonly mode: 0 }
interface C extends Node { readonly kind: K.C; readonly mode: 1; readonly text: string }
function isX(n: Node): n is X { return n.kind === K.X && n.mode === 0; }
function forward(n: X | O | C): string {
    if (isX(n)) return "X";
    return read(n);
}
`
	for _, probe := range []struct{ name, body string }{
		{"if", `if (n.mode === 1) return n.text.toUpperCase(); return "O";`},
		{"switch", `switch (n.mode) { case 1: return n.text.toUpperCase(); default: return "O"; }`},
	} {
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()
			source := prelude + "function read(n: O | C): string { " + probe.body + " }\n"
			t.Run("w01", func(t *testing.T) {
				lie := source + `const x: X = { kind: K.X, mode: 1 }; console.log(forward(x));`
				path := writeAgreementSource(t, "main.ts", lie)
				node := runAgreementNode(t, path)
				if node.code == 0 || len(node.stdout) != 0 || !strings.Contains(string(node.stderr), "TypeError") {
					t.Fatalf("Node: exit %d stdout %q stderr %q; want TypeError", node.code, node.stdout, node.stderr)
				}
				brandedStopsProgram(t, lowerAgreementEntry(t, path), "adamic: panic: field read failed: n.text is not initialized; expected string, found missing")
			})
			t.Run("honest", func(t *testing.T) {
				honest := source + `
const o: O = { kind: K.O, mode: 0 };
const c: C = { kind: K.C, mode: 1, text: "honest" };
console.log(forward(o));
console.log(forward(c));
`
				program := lowersAndAgreesWithNodeAs(t, honest, ".ts")
				if code, stdout, stderr := brandedNative(t, program); code != 0 || stdout != "O\nHONEST\n" || stderr != "" {
					t.Fatalf("native: exit %d stdout %q stderr %q", code, stdout, stderr)
				}
			})
		})
	}
}
