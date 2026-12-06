package lower

import (
	"errors"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
)

// The constructor's own nullish writes agree with Node. Keeping either Rule C arm turns its rows red.
func TestFunctionConstructorRuleCOwnWrites(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name   string
		source string
		want   string
	}{
		{"boolean", functionConstructorFlagProgram(functionConstructorRequiredFlag,
			"this.kind = kind; this.flag = undefined;", "console.log(String(value.flag));"), "undefined\n"},
		{"string", functionConstructorFlagProgram("interface S { kind: number; label: string | undefined }",
			"this.kind = kind; this.label = undefined;", "console.log(String(value.label));"), "undefined\n"},
		{"object", functionConstructorFlagProgram(
			"interface Other { id: number }\ninterface S { kind: number; parent: Other | undefined }",
			"this.kind = kind; this.parent = undefined;",
			"console.log(value.parent === undefined ? \"undefined\" : String(value.parent.id));",
		), "undefined\n"},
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
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			program := lowersAndAgreesWithNodeAs(test, row.source, ".ts")
			code, out, errs := brandedNative(test, program)
			if code != 0 || out != row.want {
				test.Fatalf("native: exit %d stdout %q stderr %q, want exit 0 and stdout %q", code, out, errs, row.want)
			}
		})
	}
}

// Prototype setters intercept the write in Node. Admitting either fixture loses its compile-time refusal.
func TestFunctionConstructorRuleCPrototypeSetterRefused(test *testing.T) {
	test.Parallel()
	const before = `interface S { label: string | undefined }
interface Allocator { getConstructor(): new () => S }
function F(this: S): void { this.label = undefined; }
const allocator: Allocator = { getConstructor: () => F as any };
`
	const after = "const value = new (allocator.getConstructor())();\n"
	for _, row := range []struct {
		name  string
		setup string
		want  string
	}{
		{
			name:  "constructor prototype",
			setup: "Object.defineProperty(F.prototype, 'label', { set(v) { console.log('intercepted') } });",
			want:  "main.ts:4:54: Adamic 0.1 refuses a cast the runtime can't check: a cast from (this: S) => void to any, where any has no type to check; type it: give the value its type where it's made, and cast from that type (adamic/no-explicit-any)",
		},
		{
			name:  "Object.prototype",
			setup: "Object.defineProperty(Object.prototype, 'label', { set(v) { console.log('intercepted') }, configurable: true });",
			want:  "main.ts:5:1: Adamic 0.1 refuses Object.defineProperty; property descriptors can change the presence, type or access behavior of fields; Adamic fields have a fixed shape and are plain loads and stores",
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			source := before + row.setup + "\n" + after
			path := writeAgreementSource(test, "main.ts", source)
			node := runAgreementNode(test, path)
			test.Logf("Node: exit %d stdout %q stderr %q", node.code, node.stdout, node.stderr)
			if node.code != 0 || string(node.stdout) != "intercepted\n" || len(node.stderr) != 0 {
				test.Fatal("Node must print intercepted and exit 0")
			}

			program, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
			if lowerSourceAsError == nil {
				agreeEntry(test, path, program, 0, nil, nil)
				code, out, errs := brandedNative(test, program)
				test.Fatalf("Adamic lowered the setter fixture. Native: exit %d stdout %q stderr %q", code, out, errs)
			}
			test.Logf("Adamic: %v", lowerSourceAsError)
			var refused *Refused
			if !errors.As(lowerSourceAsError, &refused) || !strings.HasSuffix(lowerSourceAsError.Error(), row.want) {
				test.Fatalf("want refusal %q, got %v", row.want, lowerSourceAsError)
			}
		})
	}
}

// The double assertion keeps its refusal. Erasing it would let the unchecked alias through.
func TestFunctionConstructorRuleCStrictDoubleAssertionStops(test *testing.T) {
	test.Parallel()
	source := functionConstructorFlagProgram("interface S { kind: number; label: string | undefined }",
		"this.kind = kind; this.label = undefined;", `
interface Strict { label: string }
const strict = value as unknown as Strict;
console.log(strict.label);
`)
	path := writeAgreementSource(test, "main.ts", source)
	node := runAgreementNode(test, path)
	if node.code != 0 || string(node.stdout) != "undefined\n" {
		test.Fatalf("Node: exit %d stdout %q stderr %q", node.code, node.stdout, node.stderr)
	}
	_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	const what = "a cast the runtime can't check: an `as unknown as` pair from S to Strict proves nothing about the value"
	const fix = "write a checked view, a cast to Strict from the value's own type, or a phantom brand's mint (adamic/no-unchecked-cast)"
	var refused *Refused
	if !errors.As(lowerSourceAsError, &refused) || refused.What != what || refused.Fix != fix {
		test.Fatalf("want refusal %q with fix %q, got %v", what, fix, lowerSourceAsError)
	}
}

// A method's this is outside the constructor exemption. Exempting every this write loses Rule C's stop.
func TestFunctionConstructorRuleCMethodWriteStops(test *testing.T) {
	test.Parallel()
	requireFunctionConstructorRuleCStop(test, `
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

const functionConstructorRuleCStop = "writing undefined or null into a checked field, whose checked write can't change the representation its slot holds"

// Ordinary function bodies stop at this during lowering. At Rule C itself, exempting every this write
// loses the scalar stop for the same target.
func TestFunctionConstructorRuleCOrdinaryFunctionWriteStops(test *testing.T) {
	test.Parallel()
	const source = `
interface S { flag: boolean | undefined }
function G(this: S): void { this.flag = undefined; }
`
	_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	requireFunctionConstructorRuleCNotYet(test, lowerSourceAsError, "this outside a method")

	program, check, _ := viewedElementsProgram(test, writeAgreementSource(test, "main.ts", source))
	lowering := viewedElementsLowering(program, check, nil)
	declaration := program.Files()[0].Statements.Nodes[1]
	statement := declaration.Body().AsBlock().Statements.Nodes[0]
	target := statement.AsExpressionStatement().Expression.AsBinaryExpression().Left
	if _, judgeViewAccessError := lowering.judgeViewAccess(target, true); judgeViewAccessError != nil {
		test.Fatal(judgeViewAccessError)
	}
	lowering.loweredStatements = map[*ast.Node]bool{statement: true}
	requireFunctionConstructorRuleCNotYet(test, lowering.checkSourceSlotPending(), functionConstructorRuleCStop)
}

func requireFunctionConstructorRuleCStop(test *testing.T, source string) {
	test.Helper()
	_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	requireFunctionConstructorRuleCNotYet(test, lowerSourceAsError, functionConstructorRuleCStop)
}

func requireFunctionConstructorRuleCNotYet(test *testing.T, sourceError error, want string) {
	test.Helper()
	var notYet *NotYet
	if !errors.As(sourceError, &notYet) || notYet.What != want {
		test.Fatalf("want NotYet %q, got %v", want, sourceError)
	}
}
