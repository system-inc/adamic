package lower

import (
	"errors"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
)

// The constructor's own nullish writes agree with Node. Keeping either Rule C arm turns its rows red.
func TestFunctionConstructorRuleCOwnWrites(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		name   string
		source string
		want   string
	}{
		{"boolean", functionConstructorFlagProgram(functionConstructorRequiredFlag,
			"this.kind = kind; this.flag = undefined;", "console.log(String(value.flag));"), "undefined\n"},
		{"string", functionConstructorFlagProgram("interface S { kind: number; label: string | undefined }",
			"this.kind = kind; this.label = undefined;", "console.log(String(value.label));"), "undefined\n"},
		{"object", functionConstructorFlagProgram("interface Other { id: number }\ninterface S { kind: number; parent: Other | undefined }",
			"this.kind = kind; this.parent = undefined;", "console.log(value.parent === undefined ? \"undefined\" : String(value.parent.id));"), "undefined\n"},
		{"parameter", `
interface S { label: string | undefined }
interface Allocator { getConstructor(): new (label: string | undefined) => S }
function F(this: S, label: string | undefined): void { this.label = label; }
const allocator: Allocator = { getConstructor: () => F as any };
function make(label: string | undefined): S { return new (allocator.getConstructor())(label); }
const first = make(undefined);
const second = make("hello");
console.log(String(first.label));
console.log(String(second.label));
`, "undefined\nhello\n"},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			program := lowersAndAgreesWithNodeAs(t, row.source, ".ts")
			code, out, errs := brandedNative(t, program)
			if code != 0 || out != row.want {
				t.Fatalf("native: exit %d stdout %q stderr %q, want exit 0 and stdout %q", code, out, errs, row.want)
			}
		})
	}
}

// The double assertion keeps its refusal. Erasing it would let the unchecked alias through.
func TestFunctionConstructorRuleCStrictDoubleAssertionStops(t *testing.T) {
	t.Parallel()
	source := functionConstructorFlagProgram("interface S { kind: number; label: string | undefined }",
		"this.kind = kind; this.label = undefined;", `
interface Strict { label: string }
const strict = value as unknown as Strict;
console.log(strict.label);
`)
	path := writeAgreementSource(t, "main.ts", source)
	node := runAgreementNode(t, path)
	if node.code != 0 || string(node.stdout) != "undefined\n" {
		t.Fatalf("Node: exit %d stdout %q stderr %q", node.code, node.stdout, node.stderr)
	}
	_, err := lowerSourceAs(t, source, ".ts")
	const what = "a cast the runtime can't check: an `as unknown as` pair from S to Strict proves nothing about the value"
	const fix = "write a checked view, a cast to Strict from the value's own type, or a phantom brand's mint (adamic/no-unchecked-cast)"
	var refused *Refused
	if !errors.As(err, &refused) || refused.What != what || refused.Fix != fix {
		t.Fatalf("want refusal %q with fix %q, got %v", what, fix, err)
	}
}

// A method's this is outside the constructor exemption. Exempting every this write loses Rule C's stop.
func TestFunctionConstructorRuleCMethodWriteStops(t *testing.T) {
	t.Parallel()
	requireFunctionConstructorRuleCStop(t, `
interface Base { kind: number }
interface S extends Base { flag: boolean | undefined }
class C {
    kind = 1;
    flag: boolean | undefined = false;
    clear(this: S): void { this.flag = undefined; }
}
const value = new C();
const base: Base = value;
const checked = base as S;
value.clear();
console.log(String(checked.flag));
`)
}

// Ordinary function bodies stop at this during lowering. At Rule C itself, exempting every this write
// loses the scalar stop for the same target.
func TestFunctionConstructorRuleCOrdinaryFunctionWriteStops(t *testing.T) {
	t.Parallel()
	const source = `
interface S { flag: boolean | undefined }
function G(this: S): void { this.flag = undefined; }
`
	_, err := lowerSourceAs(t, source, ".ts")
	requireFunctionConstructorRuleCNotYet(t, err, "this outside a method")

	program, check, _ := viewedElementsProgram(t, writeAgreementSource(t, "main.ts", source))
	l := viewedElementsLowering(program, check, nil)
	declaration := program.Files()[0].Statements.Nodes[1]
	statement := declaration.Body().AsBlock().Statements.Nodes[0]
	target := statement.AsExpressionStatement().Expression.AsBinaryExpression().Left
	if _, err := l.judgeViewAccess(target, true); err != nil {
		t.Fatal(err)
	}
	l.loweredStatements = map[*ast.Node]bool{statement: true}
	requireFunctionConstructorRuleCNotYet(t, l.checkSourceSlotPending(), functionConstructorRuleCStop)
}

const functionConstructorRuleCStop = "writing undefined or null into a checked field, whose checked write can't change the representation its slot holds"

func requireFunctionConstructorRuleCStop(t *testing.T, source string) {
	t.Helper()
	_, err := lowerSourceAs(t, source, ".ts")
	requireFunctionConstructorRuleCNotYet(t, err, functionConstructorRuleCStop)
}

func requireFunctionConstructorRuleCNotYet(t *testing.T, err error, want string) {
	t.Helper()
	var notYet *NotYet
	if !errors.As(err, &notYet) || notYet.What != want {
		t.Fatalf("want NotYet %q, got %v", want, err)
	}
}
