package lower

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/javascript"
)

const functionConstructorGenericGetterCacheNew = "new (TokenConstructor || (TokenConstructor = objectAllocator.getTokenConstructor()))(kind, -1, -1)"

const functionConstructorGenericGetterProgram = `enum Kind { A = 7, B = 9 }
interface Tok<TKind extends Kind> { kind: TKind; pos: number; end: number }
function TokenObject(this: Tok<Kind>, kind: Kind, pos: number, end: number): void {
    this.pos = pos;
    this.end = end;
    this.kind = kind;
}
interface Allocator { getTokenConstructor(): new <TKind extends Kind>(kind: TKind, pos: number, end: number) => Tok<TKind> }
const objectAllocator: Allocator = { getTokenConstructor: () => TokenObject as any };
let TokenConstructor: new (kind: Kind, pos: number, end: number) => Tok<Kind>;
function createBaseTokenNode(kind: Kind): Tok<Kind> {
    return ` + functionConstructorGenericGetterCacheNew + `;
}
const first = createBaseTokenNode(Kind.A);
const second = createBaseTokenNode(Kind.B);
console.log(String(first.kind) + ' ' + String(first.pos) + ' ' + String(first.end));
console.log(String(second.kind));
`

// A generic getter can fill a non-generic cache on both backends.
// Keeping the getter's old generic-signature guard refuses the cast.
func TestFunctionConstructorGenericGetterAgrees(test *testing.T) {
	test.Parallel()
	program := lowersAndAgreesWithNodeAs(test, functionConstructorGenericGetterProgram, ".ts")
	code, out, errs := brandedNative(test, program)
	const want = "7 -1 -1\n9\n"
	if code != 0 || out != want {
		test.Fatalf("native: exit %d stdout %q stderr %q, want exit 0 and %q", code, out, errs, want)
	}
}

// A direct new through the generic signature keeps its NotYet.
// Removing the new site's generic-signature guard loses that diagnostic.
func TestFunctionConstructorGenericGetterDirectNewStops(test *testing.T) {
	test.Parallel()
	source := strings.Replace(functionConstructorGenericGetterProgram, functionConstructorGenericGetterCacheNew,
		"new (objectAllocator.getTokenConstructor())(Kind.A, -1, -1)", 1)
	// The direct new infers Kind.A, so returning Tok<Kind> would stop at mutable invariance.
	source = strings.Replace(
		source,
		"createBaseTokenNode(kind: Kind): Tok<Kind>",
		"createBaseTokenNode(kind: Kind): Tok<Kind.A>",
		1,
	)
	_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	const words = "a new through a generic construct signature"
	var notYet *NotYet
	if !errors.As(lowerSourceAsError, &notYet) || !strings.Contains(lowerSourceAsError.Error(), words) {
		test.Fatalf("want a NotYet holding %q, got %v", words, lowerSourceAsError)
	}
}

// The checked view stops at the omitted end on both backends.
// Dropping the checked view lets the read continue.
func TestFunctionConstructorGenericGetterLieStopsAtTheRead(test *testing.T) {
	test.Parallel()
	source := strings.Replace(functionConstructorGenericGetterProgram, "    this.end = end;\n", "", 1)
	path := writeAgreementSource(test, "main.ts", source)
	node := runAgreementNode(test, path)
	if node.code != 0 || string(node.stdout) != "7 -1 undefined\n9\n" {
		test.Fatalf("source Node: exit %d stdout %q, want exit 0 and the lie read", node.code, node.stdout)
	}

	program := lowerAgreementEntry(test, path)
	generated := filepath.Join(test.TempDir(), "generated.mjs")
	if writeError := os.WriteFile(generated, []byte(javascript.JavaScript(program)), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	backend := runAgreementNode(test, generated)
	if backend.code != 70 || len(backend.stdout) != 0 || !strings.HasPrefix(string(backend.stderr), "adamic: panic: ") {
		test.Errorf(
			"JavaScript backend: exit %d stdout %q stderr %q, want exit 70 at the checked read of end",
			backend.code,
			backend.stdout,
			backend.stderr,
		)
	}
	code, out, errs := brandedNative(test, program)
	if code != 70 || out != "" || !strings.HasPrefix(errs, "adamic: panic: ") {
		test.Errorf("native: exit %d stdout %q stderr %q, want exit 70 at the checked read of end", code, out, errs)
	}
}

// The type-parameter guard in functionConstructorEligible leaves the cast on
// main.ts line 9 refused. Admitting generic functions loses that refusal.
func TestFunctionConstructorGenericGetterGenericFunctionStops(test *testing.T) {
	test.Parallel()
	source := strings.Replace(functionConstructorGenericGetterProgram, "TokenObject(this: Tok<Kind>, kind: Kind",
		"TokenObject<K extends Kind>(this: Tok<K>, kind: K", 1)
	_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	const words = "a cast the runtime can't check"
	var refused *Refused
	if !errors.As(lowerSourceAsError, &refused) ||
		!strings.HasPrefix(refused.What, words) ||
		!strings.Contains(refused.What, "to any, where any has no type to check") ||
		!strings.HasSuffix(refused.Where, "main.ts:9:65") {
		test.Fatalf("want a Refused holding %q at the getter cast on line 9, got %v", words, lowerSourceAsError)
	}
}
