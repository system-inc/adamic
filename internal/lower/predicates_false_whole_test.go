package lower

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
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
		{"unionRemainder", `interface Other extends Node { readonly _other: undefined }
function accept(value: Expression | Other): void {}
function use(value: Block | Expression | Other): void {
    if (isBlock(value)) return;
    accept(value);
}
use(block);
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
	loaded, err := load.Load([]string{writeAgreementSource(t, "main.ts", source)})
	if err != nil {
		t.Fatal(err)
	}
	file := loaded.Files()[0]
	c, release := loaded.Checker(context.Background(), file)
	defer release()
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
	if l.checkedPredicateFalseWhole(call, 0) {
		t.Fatal("a callable remainder is held as a closure, so the false check must stay")
	}
}
