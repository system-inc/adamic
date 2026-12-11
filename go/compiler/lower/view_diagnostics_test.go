package lower

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

func viewDiagnosticLocation(test *testing.T, name, refusal, location string) {
	test.Helper()
	path := filepath.Join("testdata", "view_diagnostics", "oct9_views_"+name+".a")
	program, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	_, lowerError := Lower(context.Background(), program)
	if lowerError == nil ||
		!strings.Contains(lowerError.Error(), refusal) ||
		!strings.Contains(lowerError.Error(), "oct9_views_"+name+".a:"+location+":") {
		test.Fatalf("want %q with source location %s, got %v", refusal, location, lowerError)
	}
}

func TestViewDiagnosticP17(test *testing.T) {
	test.Parallel()
	// Element access is refused at its key before any contract is consulted.
	viewDiagnosticLocation(test, "p17", "view member read by element access is not yet checked", "6:16")
}

// viewDiagnosticTwinLocation lowers the fixture's source as a .ts file of the same name, where its cast
// stays a checked view, so the read it was written about is reached as .a reached it before #m8dvvmf.
func viewDiagnosticTwinLocation(test *testing.T, name, refusal, location string) {
	test.Helper()
	source, readError := os.ReadFile(filepath.Join("testdata", "view_diagnostics", "oct9_views_"+name+".a"))
	if readError != nil {
		test.Fatal(readError)
	}
	program, loadError := load.Load([]string{writeAgreementSource(test, "oct9_views_"+name+".ts", string(source))})
	if loadError != nil {
		test.Fatal(loadError)
	}
	_, lowerError := Lower(context.Background(), program)
	if lowerError == nil ||
		!strings.Contains(lowerError.Error(), refusal) ||
		!strings.Contains(lowerError.Error(), "oct9_views_"+name+".ts:"+location+":") {
		test.Fatalf("twin: want %q with source location %s, got %v", refusal, location, lowerError)
	}
}

// In .a p48's cast is a downcast whose checks no proof erases, refused (#m8dvvmf) before the
// destructured read; the .ts twin pins the read's own diagnostic.
func TestViewDiagnosticP48(test *testing.T) {
	test.Parallel()
	viewDiagnosticLocation(test, "p48", "a downcast from Root to View in .a whose checks no proof erases", "5:14")
	viewDiagnosticTwinLocation(test, "p48", "unsupported collection contract", "6:9")
}

func TestViewDiagnosticP64(test *testing.T) {
	test.Parallel()
	viewDiagnosticLocation(test, "p64", "view member read by element access is not yet checked", "7:16")
}

func TestViewDiagnosticCheckedCallableField(test *testing.T) {
	test.Parallel()
	const q06 = `// q06_method_through_view.ts
enum K { A = 1, D = 4 }
interface Named { describe(): string }
interface A { readonly kind: K.A; describe(): string }
interface D { readonly kind: K.D; readonly d: number }
class Shown implements D { readonly kind = K.D as const; readonly d = 2; describe(): string { return "shown"; } }
function show(x: A | D): string { return (x as Named).describe(); }
const s: D = new Shown();
console.log(show(s));
`
	const compute = `// Function-typed field through the same union-to-interface view.
enum K { A = 1, D = 4 }
interface Named { compute: (value: number) => number }
interface A { readonly kind: K.A; compute: (value: number) => number }
interface D { readonly kind: K.D; readonly d: number }
class Shown implements D { readonly kind = K.D as const; readonly d = 2; compute = (value: number): number => value + 1; }
function show(x: A | D): number { return (x as Named).compute(2); }
const s: D = new Shown();
console.log(String(show(s)));
`
	for _, probe := range []struct {
		name, source, want string
		wantRefused        bool
	}{
		{
			"q06.ts",
			q06,
			"q06.ts:7:42: stage 0 can't lower a callable field describe read through a checked view, which needs a " +
				"check at the call (Adamic.md#casts.view-callable-read) yet",
			false,
		},
		{
			"compute.ts",
			compute,
			"compute.ts:7:42: stage 0 can't lower a callable field compute read through a checked view, which needs " +
				"a check at the call (Adamic.md#casts.view-callable-read) yet",
			false,
		},
		{
			"q06.a",
			q06,
			"q06.a:7:43: Adamic 0.1 refuses a downcast from A | D to Named in .a whose checks no proof erases; give Named a tag of its own in a discriminated union and narrow on it, as .a writes !, or build the value as a Named so the compiler can prove it, or move the file to .ts, where the cast stays a checked cast",
			true,
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			path := writeAgreementSource(test, probe.name, probe.source)
			program, loadError := load.Load([]string{path})
			if loadError != nil {
				test.Fatal(loadError)
			}
			_, lowerError := Lower(context.Background(), program)
			var refused *Refused
			var notYet *NotYet
			rightKind := errors.As(lowerError, &notYet)
			if probe.wantRefused {
				rightKind = errors.As(lowerError, &refused)
			}
			if !rightKind || lowerError.Error() != filepath.Dir(path)+string(filepath.Separator)+probe.want {
				test.Fatalf("want %q, got %v", probe.want, lowerError)
			}
		})
	}
}

// Source declarations of any stop before lowering. Exercise the checked read
// directly so this pin covers the any family in the same diagnostic branch.
func TestViewDiagnosticAnyField(test *testing.T) {
	test.Parallel()
	receiver := ir.Read{Of: ir.Object}
	read := ir.Property{
		Object: receiver, Name: "value", Of: ir.Object,
		ViewTypeId: 1, ViewReceiverTypeId: 2, ViewWhere: "any.ts:1:1",
	}
	program := &ir.Program{
		Locals:            []ir.Local{{Type: ir.Object}},
		ViewOrigins:       []ir.Expression{receiver},
		ViewContracts:     []ir.ViewContract{{Kind: ir.ViewUnknown, Name: "any", Unsupported: "any"}},
		ViewContractTypes: map[int]ir.ViewContractId{1: 1},
		CheckedFields:     map[string]bool{ir.CheckedFieldKey(2, "value"): true},
		Main:              []ir.Statement{ir.Evaluate{Value: read}},
	}
	lowering := &lowering{result: program}
	judgeCheckedViewReadsError := lowering.judgeCheckedViewReads(nil)
	const want = "any.ts:1:1: Adamic 0.1 refuses checked view read of field value with unsupported any contract; prove or implement the any contract before reading this field"
	var refused *Refused
	if !errors.As(judgeCheckedViewReadsError, &refused) || judgeCheckedViewReadsError.Error() != want {
		test.Fatalf("want %q, got %v", want, judgeCheckedViewReadsError)
	}
}

func TestViewDiagnosticScalarTwin(test *testing.T) {
	test.Parallel()
	program, lowerSourceAsError := lowerSourceAs(test, `enum K { A = 1, D = 4 }
interface Named { readonly name: string }
interface A { readonly kind: K.A; readonly name: string }
interface D { readonly kind: K.D; readonly d: number }
class Shown implements D { readonly kind = K.D as const; readonly d = 2; readonly name = "shown"; }
function show(x: A | D): string { return (x as Named).name; }
const s: D = new Shown();
console.log(show(s));
`, ".ts")
	if lowerSourceAsError != nil {
		test.Fatal(lowerSourceAsError)
	}
	if len(program.ViewOrigins) == 0 {
		test.Fatal("expected the scalar twin to lower through a checked view")
	}
}

// Language's u05 on #s03ndgw, and its plain-object twin: a field whose own view contract is a class
// instance is read through a checked view. Node prints 5, so it's owed as a NotYet naming the class
// check, never a refusal (#bfvq5hd). The static (u05) and the plain object reach the same branch.
func TestViewDiagnosticClassInstanceField(test *testing.T) {
	test.Parallel()
	const head = `interface Root { readonly kind: 'Holder'; }
class Thing { readonly n = 5; }
interface Inner { readonly tag: 'I'; readonly thing: Thing; }
interface Viewed extends Root { readonly value: Inner; }
`
	const tail = `const base: Root = raw;
const viewed = base as Viewed;
console.log(String(viewed.value.thing.n));
`
	for _, probe := range []struct{ name, source, at string }{
		{"u05.ts", head +
			"class Klass { static readonly tag = 'I' as const; static readonly thing = new Thing(); }\n" +
			"const raw = { kind: 'Holder' as const, value: Klass };\n" +
			tail, "9:20"},
		{"plain.ts", head +
			"const raw = { kind: 'Holder' as const, value: { tag: 'I' as const, thing: new Thing() } };\n" +
			tail, "8:20"},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			path := writeAgreementSource(test, probe.name, probe.source)
			program, loadError := load.Load([]string{path})
			if loadError != nil {
				test.Fatal(loadError)
			}
			_, lowerError := Lower(context.Background(), program)
			want := filepath.Dir(path) + string(filepath.Separator) + probe.name + ":" + probe.at +
				": stage 0 can't lower a class instance field thing of class Thing read through a checked view, which needs a check of the value's class at the read yet"
			var notYet *NotYet
			if !errors.As(lowerError, &notYet) || lowerError.Error() != want {
				test.Fatalf("want %q, got %v", want, lowerError)
			}
		})
	}
}

// A class-instance family found only through the field's receiver says nothing of the field, so the
// read keeps its refusal word for word, as #s6m76wp's branch keeps its own to the field's contract.
func TestViewDiagnosticClassInstanceReceiverKeepsRefusal(test *testing.T) {
	test.Parallel()
	receiver := ir.Read{Of: ir.Object}
	read := ir.Property{
		Object: receiver, Name: "value", Of: ir.Object,
		ViewTypeId: 3, ViewReceiverTypeId: 2, ViewWhere: "receiver.ts:1:1",
	}
	program := &ir.Program{
		Locals:            []ir.Local{{Type: ir.Object}},
		ViewOrigins:       []ir.Expression{receiver},
		ViewContracts:     []ir.ViewContract{{Kind: ir.ViewUnknown, Name: "Thing", Unsupported: "nominal class"}},
		ViewContractTypes: map[int]ir.ViewContractId{2: 1},
		CheckedFields:     map[string]bool{ir.CheckedFieldKey(2, "value"): true},
		Main:              []ir.Statement{ir.Evaluate{Value: read}},
	}
	lowering := &lowering{result: program}
	judgeCheckedViewReadsError := lowering.judgeCheckedViewReads(nil)
	const want = "receiver.ts:1:1: Adamic 0.1 refuses checked view read of field value with unsupported nominal class contract; prove or implement the nominal class contract before reading this field"
	var refused *Refused
	if !errors.As(judgeCheckedViewReadsError, &refused) || judgeCheckedViewReadsError.Error() != want {
		test.Fatalf("want %q, got %v", want, judgeCheckedViewReadsError)
	}
}
