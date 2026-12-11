package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

// An async promise is held as an adamic_async_promise with no object layout, but tsc lets a Promise<T> go where
// a structural PromiseLike<T> is held. On main 1c1d6568 that lowered, and clang refused the C that put an
// adamic_async_promise* where an adamic_object* goes, as an initializer and as an argument (#v5b6pzp,
// J-q0gnv3p). Ruled by Compiler: NotYet at the view, keyed on representation (shape_fit.go's
// promiseWhereObjectGoes), naming the fix. Each probe pins the whole stop, .a and .ts. A union slot holding
// PromiseLike<T> and an object literal's PromiseLike<T> field stop too: each compiled and read typeof right on
// main, but every later read types the value as an object, and `'then' in` it panicked natively where Node
// prints true (J-63e7k28, Lower's probes); those two reads are pinned as stops. The controls lower and agree
// with Node on sanitized, release and JavaScript: a promise kept typed Promise<T>, one going where a union with
// a Promise<T> member is held (taken as that member), and an await's operand, which tsc gives a PromiseLike<T>
// slot but the await reads as a promise (async_plain.a's shape). The neighbours stop where they stopped on main,
// in their own words and never in this one's: unknown, a type that names no promise (promise_into_void.go),
// Promise.all and Promise.resolve of a promise, the unproved promise surface and adoption (async.go), and an
// async function's return of a promise, Promise adoption (checkAsyncReturn), as a statement and an arrow's body,
// and a union whose object member is the object keyword (Lower's read), a type that names no promise. Mutant:
// promiseWhereObjectGoes answering "" at every stop, and every probe lowers again: to clang's error natively,
// or to the in panic.
// promiseViewLowerings bounds how many of TestPromiseIsNotYetWhereAnObjectIsHeld's subtests lower at once. A
// stop is never cached, so each one checks a fresh program with the lib and Node's types, about 2 GB resident:
// at the unit's 8-way parallelism the test alone peaked at 22.3 GB (J-v9zr89a), past go/tests/oracle#52/92's
// 16 GB share (chg_mfqwa06r, killed at 18.8 GB). Three at a time peaked at 9.4 GB (J-n38bjfq).
var promiseViewLowerings = make(chan struct{}, 3)

func TestPromiseIsNotYetWhereAnObjectIsHeld(test *testing.T) {
	test.Parallel()
	const stop = "a Promise going where a plain object type is held (keep it typed Promise<T>, or await it)"
	const literal = "const n: { p: PromiseLike<number> } = { p: Promise.resolve(7) };\n"
	const union = "const u: number | PromiseLike<number> = Promise.resolve(7);\n"
	for _, probe := range []struct{ name, source, node, where string }{
		{
			"initializer",
			"const viewed: PromiseLike<number> = Promise.resolve(7);\nconsole.log(typeof viewed);\n",
			"object\n",
			":1:37",
		},
		{
			"argument",
			"function show(value: PromiseLike<number>): string {\n\treturn typeof value;\n}\nconsole.log(show(Promise.resolve(7)));\n",
			"object\n",
			":4:18",
		},
		{"union_slot", union + "console.log(typeof u);\n", "object\n", ":1:41"},
		{
			"union_then_in",
			union + "if (typeof u !== 'number') {\n\tconsole.log(String('then' in u));\n}\n",
			"true\n",
			":1:41",
		},
		{"literal_field", literal + "console.log(typeof n.p);\n", "object\n", ":1:44"},
		{"literal_then_in", literal + "console.log(String('then' in n.p));\n", "true\n", ":1:44"},
	} {
		for _, extension := range []string{".a", ".ts"} {
			test.Run(probe.name+extension, func(test *testing.T) {
				test.Parallel()
				promiseViewLowerings <- struct{}{}
				defer func() { <-promiseViewLowerings }()
				path := filepath.Join(test.TempDir(), probe.name+extension)
				if writeError := os.WriteFile(path, []byte(probe.source), 0o644); writeError != nil {
					test.Fatal(writeError)
				}
				truth := onNode(test, path)
				if disagreement(run{stdout: []byte(probe.node)}, truth) != "" {
					test.Fatalf(
						"source Node: exit %d, stdout %q, stderr %q",
						truth.exitCode,
						truth.stdout,
						truth.stderr,
					)
				}
				_, loweredError := lowered(test, path)
				var notYet *lower.NotYet
				want := path + probe.where + ": stage 0 can't lower " + stop + " yet"
				if !errors.As(loweredError, &notYet) || loweredError.Error() != want {
					test.Fatalf("want NotYet %q, got %v", want, loweredError)
				}
			})
		}
	}
	for _, control := range []struct{ name, source, node string }{
		{"typed_promise", "const kept: Promise<number> = Promise.resolve(7);\nconsole.log(typeof kept);\n", "object\n"},
		{
			"union_promise_member",
			"const u: number | Promise<number> = Promise.resolve(7);\nconsole.log(typeof u);\n",
			"object\n",
		},
		{
			"awaited",
			"async function seven(): Promise<number> {\n\treturn 7;\n}\nasync function forwarding(): Promise<number> {\n\treturn await seven();\n}\nconsole.log(String(await (forwarding())));\n",
			"7\n",
		},
	} {
		for _, extension := range []string{".a", ".ts"} {
			test.Run(control.name+extension, func(test *testing.T) {
				test.Parallel()
				promiseViewLowerings <- struct{}{}
				defer func() { <-promiseViewLowerings }()
				path := filepath.Join(test.TempDir(), control.name+extension)
				if writeError := os.WriteFile(path, []byte(control.source), 0o644); writeError != nil {
					test.Fatal(writeError)
				}
				truth := onNode(test, path)
				if disagreement(run{stdout: []byte(control.node)}, truth) != "" {
					test.Fatalf(
						"source Node: exit %d, stdout %q, stderr %q",
						truth.exitCode,
						truth.stdout,
						truth.stderr,
					)
				}
				program, loweredError := lowered(test, path)
				if loweredError != nil {
					test.Fatalf("want it lowered, got %v", loweredError)
				}
				sanitized, _ := nativelyUncached(test, program)
				for backend, got := range map[string]run{
					"sanitized":  sanitized,
					"release":    releasedUncached(test, program),
					"javascript": onJavaScriptBackend(test, program),
				} {
					if difference := disagreement(truth, got); difference != "" {
						test.Errorf("%s: %s, stderr %q", backend, difference, got.stderr)
					}
				}
			})
		}
	}
	for _, neighbour := range []struct{ name, source, words string }{
		{
			"unknown_slot",
			"const v: unknown = Promise.resolve(7);\nconsole.log(typeof v);\n",
			"a type that names no Promise",
		},
		{
			"promise_all",
			"async function main(): Promise<void> {\n\tconst values = await Promise.all([Promise.resolve(1), Promise.resolve(2)]);\n\tconsole.log(String(values[0] + values[1]));\n}\nvoid main();\n",
			"Promise.all and the unproved Promise surface",
		},
		{
			"resolve_adopts",
			"async function main(): Promise<void> {\n\tconst inner = Promise.resolve(3);\n\tconsole.log(String(await Promise.resolve(inner)));\n}\nvoid main();\n",
			"Promise thenables",
		},
		{
			"async_return_adopts",
			"async function f(p: Promise<number>): Promise<number> {\n\treturn p;\n}\nconsole.log(String(await f(Promise.resolve(7))));\n",
			"Promise adoption",
		},
		{
			"union_object_keyword",
			"const u: number | object = Promise.resolve(7);\nif (typeof u === 'object') {\n\tconsole.log(String('then' in u));\n}\n",
			"a type that names no Promise",
		},
		{
			"async_arrow_adopts",
			"const f = async (p: Promise<number>): Promise<number> => p;\nconsole.log(String(await f(Promise.resolve(7))));\n",
			"Promise adoption",
		},
	} {
		for _, extension := range []string{".a", ".ts"} {
			test.Run(neighbour.name+extension, func(test *testing.T) {
				test.Parallel()
				promiseViewLowerings <- struct{}{}
				defer func() { <-promiseViewLowerings }()
				path := filepath.Join(test.TempDir(), neighbour.name+extension)
				if writeError := os.WriteFile(path, []byte(neighbour.source), 0o644); writeError != nil {
					test.Fatal(writeError)
				}
				_, loweredError := lowered(test, path)
				if loweredError == nil ||
					strings.Contains(loweredError.Error(), stop) ||
					!strings.Contains(loweredError.Error(), neighbour.words) {
					test.Fatalf(
						"want it stopped in its own words, %q, as on main, got %v",
						neighbour.words,
						loweredError,
					)
				}
				test.Logf("%s stops as on main: %v", neighbour.name+extension, loweredError)
			})
		}
	}
}
