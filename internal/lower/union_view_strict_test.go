package lower

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/load"
)

// unionViewBuildInfos are tsc's build infos (builder.ts:1207) as the kept stop of #eg3krrp held them: a union
// target whose members hold an array field, which legacyView can't hold, so its view is the strict engine's.
const unionViewBuildInfos = "interface BuildInfo { readonly version: string } interface BundleInfo extends BuildInfo { readonly fileNames: readonly string[]; readonly errorCount: number } interface ProjectInfo extends BuildInfo { readonly fileNames: readonly string[]; readonly root: readonly number[]; readonly errorCount: number } "

// unionViewTargets are tsc's type references beside an anonymous type, whose members hold target at different
// types: Anon's its own kind or undefined, Ref's a Generic.
const unionViewTargets = "interface Type { readonly flags: number } interface Generic { readonly flags: number; readonly arity: number } interface Anon { readonly flags: number; readonly target: Anon | undefined } interface Ref { readonly flags: number; readonly target: Generic; readonly node: string } const generic: Generic = { flags: 8, arity: 1 }; const ref: Ref = { flags: 4, target: generic, node: 'n' }; const anon: Anon = { flags: 16, target: undefined }; const outer: Anon = { flags: 32, target: anon }; "

// unionViewLiterals is getPropertyNameFromType's shape (checker.ts), every field readonly as tsc's are: value is
// a string in one member and a number in the other.
const unionViewLiterals = "interface StringLit { readonly flags: 1; readonly value: string } interface NumberLit { readonly flags: 2; readonly value: number } interface Other { readonly flags: 4 } function nameOf(x: StringLit | NumberLit | Other): string { return String((x as StringLit | NumberLit).value); } "

// unionViewRootLength reads root, a field only ProjectInfo declares, through the union view once a user-defined
// type predicate whose body reads only a shared field narrows the view to ProjectInfo. `in` is no road there:
// it's refused on a union of object types before the view is made ("in that narrows a union of object types").
const unionViewRootLength = "function isProject(v: BundleInfo | ProjectInfo): v is ProjectInfo { return v.errorCount > 0; } function rootLength(x: BuildInfo): void { const v = x as BundleInfo | ProjectInfo; if (isProject(v)) console.log(String(v.root.length)); } "

// unionViewStrictAgrees lowers a row that must lower and holds it to Node, on the JavaScript backend as
// lowersAndAgreesWithNodeAs does and on the sanitized native. It lowers the row itself first, so a refusal names
// the row: the mutants of union_view_strict_mutants_test.go are caught by those words, and the compiler bug of a
// hand-off that registered checks (unionViewHandOffRegistered) is told apart from any other stop.
func unionViewStrictAgrees(t *testing.T, name, source, stdout string) {
	t.Helper()
	path := writeAgreementSource(t, "main.ts", source)
	checked, err := load.Load([]string{path})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	program, err := Lower(context.Background(), checked)
	switch {
	case err != nil && strings.Contains(err.Error(), unionViewHandOffRegistered):
		t.Fatalf("union view strict row %s met the compiler bug: %v", name, err)
	case err != nil:
		t.Fatalf("union view strict row %s was refused: %v", name, err)
	}
	agreeEntry(t, path, program, 0, nil, nil)
	if code, out, errs := brandedNative(t, program); code != 0 || out != stdout {
		t.Fatalf("union view strict row %s natively: exit %d, stdout %q, stderr %.300q; want %q, as Node prints", name, code, out, errs, stdout)
	}
}

// unionViewStrictStops lowers a lie and holds the sanitized native to a loud stop before anything prints, as
// cast_untagged_union_test.go's lie rows do, and, where javaScript is set, the JavaScript backend too, each in
// the runtime's panic words.
func unionViewStrictStops(t *testing.T, name, source string, javaScript bool) {
	t.Helper()
	program, err := lowerSourceAs(t, source, ".ts")
	if err != nil {
		t.Fatalf("union view strict row %s was refused: %v", name, err)
	}
	if code, stdout, stderr := brandedNative(t, program); code == 0 || stdout != "" || !strings.Contains(stderr, "adamic: panic: ") {
		t.Fatalf("union view strict row %s natively: exit %d, stdout %q, stderr %.300q; want a loud stop before anything prints, where Node prints the lie", name, code, stdout, stderr)
	}
	if !javaScript {
		return
	}
	generated := filepath.Join(t.TempDir(), "generated.mjs")
	if err := os.WriteFile(generated, []byte(javascript.JavaScript(program)), 0o644); err != nil {
		t.Fatal(err)
	}
	if observed := runAgreementNode(t, generated); observed.code == 0 || len(observed.stdout) != 0 || !strings.Contains(string(observed.stderr), "adamic: panic: ") {
		t.Fatalf("union view strict row %s on the JavaScript backend: exit %d, stdout %q, stderr %.300q; want a loud stop before anything prints", name, observed.code, observed.stdout, observed.stderr)
	}
}

// A union target holding a field legacyView can't hold is viewed by the strict engine (#bvrdq84, Lower's ruling
// with five conditions): a scalar read and an array read through BundleInfo | ProjectInfo, the view escaping into
// a function that reads its array, and a field its members hold at different types (target), read beside it and
// then through it. Every row agrees with Node on the JavaScript backend and the sanitized native (Lower's
// condition 2 for target). A field only one member declares reads through its member's contract once a type
// predicate narrows the view to it (condition 4). A field the members store in different representations stops
// at its read instead (TestUnionViewStrictReadStops). Mutants (union_view_strict_mutants_test.go): view ignoring
// the hand-off reds "array read" with its refusal, and legacyView registering a view source before it hands off
// reds it with the compiler bug.
func TestUnionViewStrictLowers(t *testing.T) {
	t.Parallel()
	for _, row := range []struct{ name, source, stdout string }{
		{"scalar read", unionViewBuildInfos + "function f(info: BuildInfo): number { return (info as BundleInfo | ProjectInfo).errorCount; } const b: BundleInfo = { version: '1', fileNames: ['a'], errorCount: 2 }; console.log(String(f(b)));", "2\n"},
		{"array read", unionViewBuildInfos + "function f(info: BuildInfo): number { return (info as BundleInfo | ProjectInfo).fileNames.length; } const p: ProjectInfo = { version: '1', fileNames: ['a', 'b'], root: [0], errorCount: 0 }; console.log(String(f(p)));", "2\n"},
		{"escape", unionViewBuildInfos + "function count(view: { readonly fileNames: readonly string[] }): number { return view.fileNames.length; } function f(info: BuildInfo): number { return count(info as BundleInfo | ProjectInfo); } const b: BundleInfo = { version: '1', fileNames: ['a', 'b', 'c'], errorCount: 0 }; console.log(String(f(b)));", "3\n"},
		{"flags beside target", unionViewTargets + "function flagsOf(t: Type): number { return (t as Anon | Ref).flags; } console.log(String(flagsOf(ref)) + ' ' + String(flagsOf(anon)));", "4 16\n"},
		{"target then flags", unionViewTargets + "function targetFlags(t: Type): number { const target = (t as Anon | Ref).target; return target === undefined ? -1 : target.flags; } console.log(String(targetFlags(ref)) + ' ' + String(targetFlags(anon)) + ' ' + String(targetFlags(outer)));", "8 -1 16\n"},
		{"a field one member declares", unionViewBuildInfos + unionViewRootLength + "const p: ProjectInfo = { version: '1', fileNames: [], root: [1, 2], errorCount: 1 }; rootLength(p);", "2\n"},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			unionViewStrictAgrees(t, row.name, row.source, row.stdout)
		})
	}
}

// A lie read through the strict engine's union view stops loudly on both backends where Node prints it (Lower's
// condition 3): a build info holding neither member's errorCount, and one whose fileNames is a number. A field
// only one member declares stays a checked read (condition 4): a root that's a number, read once the predicate
// says ProjectInfo, stops natively.
func TestUnionViewStrictLiesStop(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		name, source string
		javaScript   bool
	}{
		{"errorCount missing", unionViewBuildInfos + "function f(info: BuildInfo): number { return (info as BundleInfo | ProjectInfo).errorCount; } console.log(String(f({ version: 'v' } as BuildInfo)));", true},
		{"fileNames a number", unionViewBuildInfos + "function f(info: BuildInfo): number { return (info as BundleInfo | ProjectInfo).fileNames.length; } console.log(String(f({ version: 'v', fileNames: 7, errorCount: 3 } as BuildInfo)));", true},
		{"root a number", unionViewBuildInfos + unionViewRootLength + "rootLength({ version: 'v', fileNames: [], errorCount: 1, root: 7 } as BuildInfo);", false},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			unionViewStrictStops(t, row.name, row.source, row.javaScript)
		})
	}
}

// getPropertyNameFromType's value, a string in StringLit and a number in NumberLit, read through the cast's
// view, stops at the read, NotYet: the members store .value in different representations, and no field read
// through a union emits that yet (object.go's unionFieldStorageDiffers). With its fields writable the cast was
// refused first (castUnionWrites' flags), so the cast's stop moved to the read, which is what #bvrdq84 allows;
// reading .value member by member is Compiler's question 3, not this head's. The stale twin (flags saying string,
// value a number) is gone with the honest row: the stop is nameOf's own lowering, so no program holding nameOf
// lowers and none reaches a read for a lie to fail at. The untagged twin, A | B's shared, is
// TestUntaggedUnionCastsKeepTheirStops' row.
func TestUnionViewStrictReadStops(t *testing.T) {
	t.Parallel()
	_, err := lowerSourceAs(t, unionViewLiterals+"const s: StringLit = { flags: 1, value: 'a' }; const n: NumberLit = { flags: 2, value: 7 }; console.log(nameOf(s)); console.log(nameOf(n));", ".ts")
	want := "a field read through a union whose members store .value in different representations"
	var notYet *NotYet
	if !errors.As(err, &notYet) || !strings.Contains(err.Error(), want) {
		t.Fatalf("want NotYet holding %q, got %v", want, err)
	}
}
