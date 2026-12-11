package lower

import (
	"errors"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/javascript"
)

const predicateKindSetTypes = `
const enum K { Import, Reference, TypeDirective, LibDirective, Root, Library }
interface Ref { kind: K.Import | K.Reference | K.TypeDirective | K.LibDirective; file: string; index: number }
interface Root { kind: K.Root; name: string }
interface Library { kind: K.Library; name: string }
type Reason = Ref | Root | Library;
`

const predicateKindSetShow = `
function show(r: Reason | undefined): void {
    if (isRef(r)) console.log(r.file + ":" + r.index.toFixed(0));
}
`

func TestCheckedPredicateKindSet(test *testing.T) {
	test.Parallel()
	test.Run("ReferencedFile", func(test *testing.T) {
		test.Parallel()
		path := writeAgreementSource(test, "main.ts", predicateKindSetTypes+`
function isRef(r: Reason | undefined): r is Ref {
    switch (r?.kind) {
        case K.Import:
        case K.Reference:
        case K.TypeDirective:
        case K.LibDirective:
            return true;
        default:
            return false;
    }
}
function show(r: Reason | undefined): void {
    if (isRef(r)) console.log(r.file + ":" + r.index.toFixed(0));
    else if (r !== undefined) console.log(r.name);
}
show({ kind: K.Import, file: "import", index: 0 });
show({ kind: K.Reference, file: "reference", index: 1 });
show({ kind: K.TypeDirective, file: "type", index: 2 });
show({ kind: K.LibDirective, file: "lib", index: 3 });
show({ kind: K.Root, name: "root" });
show({ kind: K.Library, name: "library" });
show(undefined);
`)
		want := runAgreementNode(test, path)
		if want.code != 0 || string(want.stdout) != "import:0\nreference:1\ntype:2\nlib:3\nroot\nlibrary\n" {
			test.Fatalf("Node exit %d stdout %q stderr %q", want.code, want.stdout, want.stderr)
		}
		program := agreeEntry(test, path, nil, 0, nil, nil)
		code, stdout, stderr := brandedNative(test, program)
		compareAgreement(test, nodeObservation{[]byte(stdout), []byte(stderr), code}, want)
	})

	test.Run("wrong_kind", func(test *testing.T) {
		test.Parallel()
		checkPredicateKindSetFailure(test, predicateKindSetTypes+`
function isRef(r: Reason | undefined): r is Ref { return r !== undefined; }
`+predicateKindSetShow+`
show({ kind: K.Root, name: "root" });
console.log("unreachable");
`, "predicate isRef at ", "true branch")
	})

	test.Run("wrong_layout", func(test *testing.T) {
		test.Parallel()
		checkPredicateKindSetFailure(test, predicateKindSetTypes+`
interface Wide { kind: K; file: string; index?: number }
function isRef(r: Wide): r is Ref { return r.file !== ""; }
function show(r: Wide): void {
    if (isRef(r)) console.log(r.file + ":" + r.index.toFixed(0));
}
const bad: Wide = { kind: K.Import, file: "import" };
show(bad);
console.log("unreachable");
`, "field read failed: r.index", "expected number")
	})
}

func checkPredicateKindSetFailure(test *testing.T, source string, first, second string) {
	test.Helper()
	path := writeAgreementSource(test, "main.ts", source)
	want := runAgreementNode(test, path)
	if want.code != 70 || len(want.stdout) != 0 || !strings.Contains(string(want.stderr), "TypeError") {
		test.Fatalf(
			"Node exit %d stdout %q stderr %q, want an uncaught TypeError without stdout",
			want.code,
			want.stdout,
			want.stderr,
		)
	}
	program := lowerAgreementEntry(test, path)
	generated := writeAgreementSource(test, "generated.mjs", javascript.JavaScript(program))
	check := func(backend string, got nodeObservation) {
		test.Helper()
		message := string(got.stderr)
		if got.code != 70 || len(got.stdout) != 0 || !strings.HasPrefix(message, "adamic: panic: ") ||
			!strings.Contains(message, first) || !strings.Contains(message, second) {
			test.Fatalf(
				"%s exit %d stdout %q stderr %q, want exit 70 with %q and %q",
				backend,
				got.code,
				got.stdout,
				got.stderr,
				first,
				second,
			)
		}
	}
	check("JavaScript", runAgreementNode(test, generated))
	code, stdout, stderr := brandedNative(test, program)
	check("sanitized native", nodeObservation{[]byte(stdout), []byte(stderr), code})
}

func TestCheckedPredicateKindSetRefusals(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct {
		name, declarations, kind string
	}{
		{"nonliteral", "", "kind: 1 | string"},
		{"getter", "", "get kind(): 1 | 2"},
		{"open_enum", "const enum K { First = 1, Other = 2 }", "kind: K"},
		{
			"duplicate_values",
			"const enum A { First = 1, Other = 2 }; const enum B { First = 1, Other = 3 };",
			"kind: A.First | B.First",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			source := probe.declarations + `
interface Wide { kind: number | string }
interface Target { ` + probe.kind + `; index: number }
function isTarget(value: Wide): value is Target { return value.kind !== 99; }
function show(value: Wide): void { if (isTarget(value)) console.log(String(value.index)); }
show({kind: 1});
`
			_, lowerTypeScriptAssertionSourceError := lowerTypeScriptAssertionSource(test, source)
			var pending *NotYet
			if !errors.As(lowerTypeScriptAssertionSourceError, &pending) ||
				pending.What != "checked predicate overload target Target" {
				test.Fatalf(
					"want existing checked predicate overload target Target stop, got %v",
					lowerTypeScriptAssertionSourceError,
				)
			}
		})
	}
}

const predicateKindSetFalse = `
interface Ref { kind: 1 | 2; marked: boolean; file: string }
interface Other { kind: 3; marked: boolean; name: string }
type Reason = Ref | Other;
function isRef(reason: Reason): reason is Ref { return reason.marked; }
function show(reason: Reason): void {
    if (isRef(reason)) console.log(reason.file);
    else console.log(reason.name.toUpperCase());
}
`

func TestCheckedPredicateKindSetFalse(test *testing.T) {
	test.Parallel()
	test.Run("overlap", func(test *testing.T) {
		test.Parallel()
		source := strings.Replace(predicateKindSetFalse, "kind: 3", "kind: 1", 1) +
			`show({ kind: 1, marked: false, name: "other" });`
		_, lowerTypeScriptAssertionSourceError := lowerTypeScriptAssertionSource(test, source)
		var pending *NotYet
		if !errors.As(lowerTypeScriptAssertionSourceError, &pending) ||
			pending.What != "checked predicate membership over an open tag domain" {
			test.Fatalf("want the open tag domain stop, got %v", lowerTypeScriptAssertionSourceError)
		}
	})

	for _, probe := range []struct{ name, source, stdout string }{
		{"disjoint", predicateKindSetFalse + `show({ kind: 3, marked: false, name: "other" });`, "OTHER\n"},
		{"unobserved_overlap", strings.ReplaceAll(
			strings.Replace(predicateKindSetFalse, "kind: 3", "kind: 1", 1),
			"else console.log(reason.name.toUpperCase());",
			"",
		) +
			`show({ kind: 1, marked: false, name: "other" });
show({ kind: 2, marked: true, file: "ref" });`, "ref\n"},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			program := lowersAndAgreesWithNodeAs(test, probe.source, ".ts")
			code, stdout, stderr := brandedNative(test, program)
			if code != 0 || stdout != probe.stdout || stderr != "" {
				test.Fatalf("native exit %d stdout %q stderr %q, want %q", code, stdout, stderr, probe.stdout)
			}
		})
	}

	test.Run("lying_false", func(test *testing.T) {
		test.Parallel()
		checkPredicateKindSetFailure(test, predicateKindSetFalse+`
show({ kind: 1, marked: false, file: "ref" });
console.log("unreachable");
`, "predicate isRef at ", "false branch")
	})
}
