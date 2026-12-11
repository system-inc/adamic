package lower

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/compiler/load"
)

// unionViewBuildInfos are tsc's build infos (builder.ts:1207) as the kept stop of #eg3krrp held them: a union
// target whose members hold an array field, which legacyView can't hold, so its view is the strict engine's.
const unionViewBuildInfos = "interface BuildInfo { readonly version: string } interface BundleInfo extends BuildInfo { readonly fileNames: readonly string[]; readonly errorCount: number } interface ProjectInfo extends BuildInfo { readonly fileNames: readonly string[]; readonly root: readonly number[]; readonly errorCount: number } "

// unionViewTargets are tsc's type references beside an anonymous type, whose members hold target at different
// types: Anon's its own kind or undefined, Ref's a Generic.
const unionViewTargets = "interface Type { readonly flags: number } interface Generic { readonly flags: number; readonly arity: number } interface Anon { readonly flags: number; readonly target: Anon | undefined } interface Ref { readonly flags: number; readonly target: Generic; readonly node: string } const generic: Generic = { flags: 8, arity: 1 }; const ref: Ref = { flags: 4, target: generic, node: 'n' }; const anon: Anon = { flags: 16, target: undefined }; const outer: Anon = { flags: 32, target: anon }; "

// unionViewLiterals is getPropertyNameFromType's shape (checker.ts), every field readonly as tsc's are: value is
// a string in one member and a number in the other, so its read through the view is judged member by member.
const unionViewLiterals = "interface StringLit { readonly flags: 1; readonly value: string } interface NumberLit { readonly flags: 2; readonly value: number } interface Other { readonly flags: 4 } function nameOf(x: StringLit | NumberLit | Other): string { return String((x as StringLit | NumberLit).value); } "

// unionViewStrictAgrees lowers a row that must lower and holds it to Node, on the JavaScript backend as
// lowersAndAgreesWithNodeAs does and on the sanitized native. It lowers the row itself first, so a refusal names
// the row: the mutants of union_view_strict_mutants_test.go are caught by those words, and the compiler bug of a
// hand-off that registered checks (unionViewHandOffRegistered) is told apart from any other stop.
func unionViewStrictAgrees(test *testing.T, name, source, stdout string) {
	test.Helper()
	path := writeAgreementSource(test, "main.ts", source)
	checked, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatalf("Load: %v", loadError)
	}
	program, lowerError := Lower(context.Background(), checked)
	switch {
	case lowerError != nil && strings.Contains(lowerError.Error(), unionViewHandOffRegistered):
		test.Fatalf("union view strict row %s met the compiler bug: %v", name, lowerError)
	case lowerError != nil:
		test.Fatalf("union view strict row %s was refused: %v", name, lowerError)
	}
	agreeEntry(test, path, program, 0, nil, nil)
	if code, out, errs := brandedNative(test, program); code != 0 || out != stdout {
		test.Fatalf(
			"union view strict row %s natively: exit %d, stdout %q, stderr %.300q; want %q, as Node prints",
			name,
			code,
			out,
			errs,
			stdout,
		)
	}
}

// unionViewStrictStops lowers a lie and holds the sanitized native to a loud stop before anything prints, as
// cast_untagged_union_test.go's lie rows do, and, where javaScript is set, the JavaScript backend too, each in
// the runtime's panic words.
func unionViewStrictStops(test *testing.T, name, source string, javaScript bool) {
	test.Helper()
	program, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	if lowerSourceAsError != nil {
		test.Fatalf("union view strict row %s was refused: %v", name, lowerSourceAsError)
	}
	if code, stdout, stderr := brandedNative(
		test,
		program,
	); code == 0 || stdout != "" || !strings.Contains(stderr, "adamic: panic: ") {
		test.Fatalf(
			"union view strict row %s natively: exit %d, stdout %q, stderr %.300q; want a loud stop before anything prints, where Node prints the lie",
			name,
			code,
			stdout,
			stderr,
		)
	}
	if !javaScript {
		return
	}
	generated := filepath.Join(test.TempDir(), "generated.mjs")
	if writeError := os.WriteFile(generated, []byte(javascript.JavaScript(program)), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	if observed := runAgreementNode(test, generated); observed.code == 0 ||
		len(observed.stdout) != 0 ||
		!strings.Contains(string(observed.stderr), "adamic: panic: ") {
		test.Fatalf(
			"union view strict row %s on the JavaScript backend: exit %d, stdout %q, stderr %.300q; want a loud stop before anything prints",
			name,
			observed.code,
			observed.stdout,
			observed.stderr,
		)
	}
}

// A union target holding a field legacyView can't hold is viewed by the strict engine (#bvrdq84, Lower's ruling
// with five conditions): a scalar read and an array read through BundleInfo | ProjectInfo, the view escaping into
// a function that reads its array, a field its members hold at different types (target), read beside it and then
// through it, and getPropertyNameFromType's value, which its members store in different representations, read for
// each kind. Every row agrees with Node on the JavaScript backend and the sanitized native (Lower's condition 2 for
// target and value).
//
// value's stale twins agree too, printing 5 and x as Node does: flags saying string over the number 5, and flags
// saying number over the string 'x', each a checked downcast to its literal from a declared type whose value is
// string | number. A tag that lies about its member isn't checked by a view of the union: the one read of value is
// nameOf's, through StringLit | NumberLit, where value is string | number, which 5 and 'x' each are, and nothing
// reads either through StringLit or NumberLit, so no view promises that flags and value agree. The value is read
// at the representation it holds, a number as a number and a string as a string, under the sanitized native too
// (#svtsk2x's hazard, answered). An `as unknown as` pair is no road to a twin: .ts refuses it at the cast as
// proving nothing about the value.
//
// No road reaches a field only one member declares through the union view today (condition 4 has no row): `in`
// is refused on a union of object types before the view is made ("in that narrows a union of object types"), and
// a user-defined type predicate narrowing the view to ProjectInfo is NotYet at its call ("checked predicate
// overload target ProjectInfo").
//
// Mutants (union_view_strict_mutants_test.go): view ignoring the hand-off reds "array read" with its refusal, and
// legacyView registering a view source before it hands off reds it with the compiler bug.
func TestUnionViewStrictLowers(test *testing.T) {
	test.Parallel()
	for _, row := range []struct{ name, source, stdout string }{
		{
			"scalar read",
			unionViewBuildInfos +
				"function f(info: BuildInfo): number { return (info as BundleInfo | ProjectInfo).errorCount; } const b: BundleInfo = { version: '1', fileNames: ['a'], errorCount: 2 }; console.log(String(f(b)));",
			"2\n",
		},
		{
			"array read",
			unionViewBuildInfos +
				"function f(info: BuildInfo): number { return (info as BundleInfo | ProjectInfo).fileNames.length; } const p: ProjectInfo = { version: '1', fileNames: ['a', 'b'], root: [0], errorCount: 0 }; console.log(String(f(p)));",
			"2\n",
		},
		{
			"escape",
			unionViewBuildInfos +
				"function count(view: { readonly fileNames: readonly string[] }): number { return view.fileNames.length; } function f(info: BuildInfo): number { return count(info as BundleInfo | ProjectInfo); } const b: BundleInfo = { version: '1', fileNames: ['a', 'b', 'c'], errorCount: 0 }; console.log(String(f(b)));",
			"3\n",
		},
		{
			"flags beside target",
			unionViewTargets +
				"function flagsOf(t: Type): number { return (t as Anon | Ref).flags; } console.log(String(flagsOf(ref)) + ' ' + String(flagsOf(anon)));",
			"4 16\n",
		},
		{
			"target then flags",
			unionViewTargets +
				"function targetFlags(t: Type): number { const target = (t as Anon | Ref).target; return target === undefined ? -1 : target.flags; } console.log(String(targetFlags(ref)) + ' ' + String(targetFlags(anon)) + ' ' + String(targetFlags(outer)));",
			"8 -1 16\n",
		},
		{
			"value of each literal",
			unionViewLiterals +
				"const s: StringLit = { flags: 1, value: 'a' }; const n: NumberLit = { flags: 2, value: 7 }; console.log(nameOf(s)); console.log(nameOf(n));",
			"a\n7\n",
		},
		{
			"stale string value",
			unionViewLiterals +
				"const loose: { readonly flags: 1; readonly value: string | number } = { flags: 1, value: 5 }; console.log(nameOf(loose as StringLit));",
			"5\n",
		},
		{
			"stale number value",
			unionViewLiterals +
				"const loose: { readonly flags: 2; readonly value: string | number } = { flags: 2, value: 'x' }; console.log(nameOf(loose as NumberLit));",
			"x\n",
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			unionViewStrictAgrees(test, row.name, row.source, row.stdout)
		})
	}
}

// A lie read through the strict engine's union view stops loudly on both backends where Node prints it (Lower's
// condition 3): a build info holding neither member's errorCount, and one whose fileNames is a number.
func TestUnionViewStrictLiesStop(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name, source string
		javaScript   bool
	}{
		{
			"errorCount missing",
			unionViewBuildInfos +
				"function f(info: BuildInfo): number { return (info as BundleInfo | ProjectInfo).errorCount; } console.log(String(f({ version: 'v' } as BuildInfo)));",
			true,
		},
		{
			"fileNames a number",
			unionViewBuildInfos +
				"function f(info: BuildInfo): number { return (info as BundleInfo | ProjectInfo).fileNames.length; } console.log(String(f({ version: 'v', fileNames: 7, errorCount: 3 } as BuildInfo)));",
			true,
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			unionViewStrictStops(test, row.name, row.source, row.javaScript)
		})
	}
}
