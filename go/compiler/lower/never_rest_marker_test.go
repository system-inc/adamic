package lower

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/javascript"
)

// tsc's debug.ts hands assertEachIsDefined, a generic overload set, to assertIsDefined as
// `stackCrawlMark || assertEachIsDefined`, where stackCrawlMark?: AnyFunction and AnyFunction is
// (...args: never[]) => void. A function whose every value, by the program-wide flow proof, only goes
// into never-rest slots, is compared, or is handed to Error.captureStackTrace is lowered as its identity
// marker (lowering_never_rest_marker.go, #avqasqt): one closure per function whose body never runs the
// declaration. These pins hold the shape and the proof's edges. tsc's shape lowers and agrees with Node,
// natively too, in .ts, in .a without asserts signatures, and through Error.captureStackTrace; two
// markers are === to themselves and not to each other; a cycle handing the mark back and forth proves;
// an export read as a value in another module proves; a one-signature generic proves where it stopped
// without a concrete contextual signature. Any use off the proof's list keeps main's road and main's
// stop: a call through the slot, a field, a variable, an ordinary function slot, typeof or .length
// through the parameter, and a shorthand property, whose identity then agrees with Node through the
// forwarder. Mutants, as patch files beside the brief: neverRestOnly answering yes for every function
// declaration reddens the off-list pins (3, 4, 5, 9, 7b); one marker for every function reddens the
// identity pin (2); (a) accepting without following the parameter reddens the call and typeof pins (3,
// 9); the proof accepting a followed parameter's call with callClosure's never-rest stop removed reddens
// pin 3; the binding's never-rest branch removed reddens tsc's shape at the refusal pass's binding stop.
// TestNeverRestMarkerFence holds the stub's panic on every run, calling a marker the IR's own way.

// neverRestTsc is tsc's shape (debug.ts's fail, assertIsDefined and assertEachIsDefined), with the
// mark's presence said in fail's message, since captureStackTrace's stack is nothing a program reads.
const neverRestTsc = "interface Node {\n" +
	"\treadonly kind: number;\n" +
	"}\n" +
	"type AnyFunction = (...args: never[]) => void;\n" +
	"function fail(message: string, mark?: AnyFunction): never {\n" +
	"\tif (mark === undefined) {\n" +
	"\t\tthrow new Error(message);\n" +
	"\t}\n" +
	"\tthrow new Error(message + ' (marked)');\n" +
	"}\n" +
	"function assertIsDefined<T>(value: T, message?: string, mark?: AnyFunction): asserts value is NonNullable<T> {\n" +
	"\tif (value === undefined || value === null) {\n" +
	"\t\tfail(message ?? 'undefined', mark || assertIsDefined);\n" +
	"\t}\n" +
	"}\n" +
	"function assertEachIsDefined<T extends Node>(value: readonly T[], message?: string, mark?: AnyFunction): " +
	"asserts value is readonly T[];\n" +
	"function assertEachIsDefined<T>(value: readonly T[], message?: string, mark?: AnyFunction): asserts value is " +
	"readonly NonNullable<T>[];\n" +
	"function assertEachIsDefined<T>(value: readonly T[], message?: string, mark?: AnyFunction) {\n" +
	"\tfor (const v of value) {\n" +
	"\t\tassertIsDefined(v, message, mark || assertEachIsDefined);\n" +
	"\t}\n" +
	"}\n"

// neverRestTscA is neverRestTsc in .a, without the asserts signatures, whose predicate .a stops first.
const neverRestTscA = "interface Node {\n" +
	"\treadonly kind: number;\n" +
	"}\n" +
	"type AnyFunction = (...args: never[]) => void;\n" +
	"function fail(message: string, mark?: AnyFunction): never {\n" +
	"\tif (mark === undefined) {\n" +
	"\t\tthrow new Error(message);\n" +
	"\t}\n" +
	"\tthrow new Error(message + ' (marked)');\n" +
	"}\n" +
	"function assertIsDefined<T>(value: T, message?: string, mark?: AnyFunction): void {\n" +
	"\tif (value === undefined) {\n" +
	"\t\tfail(message ?? 'undefined', mark || assertIsDefined);\n" +
	"\t}\n" +
	"}\n" +
	"function assertEachIsDefined<T extends Node>(value: readonly T[], message?: string, mark?: AnyFunction): void;\n" +
	"function assertEachIsDefined<T>(value: readonly T[], message?: string, mark?: AnyFunction): void;\n" +
	"function assertEachIsDefined<T>(value: readonly T[], message?: string, mark?: AnyFunction): void {\n" +
	"\tfor (const v of value) {\n" +
	"\t\tassertIsDefined(v, message, mark || assertEachIsDefined);\n" +
	"\t}\n" +
	"}\n"

// neverRestTscRun runs tsc's shape on an honest array, then on one with a hole, whose fail throws with
// the mark present: the marker is truthy, so `mark || assertIsDefined` keeps it.
const neverRestTscRun = "const nodes: readonly Node[] = [{ kind: 1 }, { kind: 2 }];\n" +
	"assertEachIsDefined(nodes);\n" +
	"console.log('ok');\n" +
	"const holes: readonly (Node | undefined)[] = [{ kind: 1 }, undefined];\n" +
	"try {\n" +
	"\tassertEachIsDefined(holes, 'a hole');\n" +
	"} catch (error) {\n" +
	"\tif (error instanceof Error) {\n" +
	"\t\tconsole.log(error.message);\n" +
	"\t}\n" +
	"}\n" +
	"console.log('after');\n"

// neverRestOverloaded declares f, an overload set main reads as a value only by functionValue's stop, in
// six lines, so each off-list pin's stop is at a line of its own after them.
const neverRestOverloaded = "type AnyFunction = (...args: never[]) => void;\n" +
	"function f(): void;\n" +
	"function f(label: string): void;\n" +
	"function f(label?: string): void {\n" +
	"\tconsole.log(label ?? 'f');\n" +
	"}\n"

// neverRestOverloadedStop is main's stop for f read as a value, at a line and column.
func neverRestOverloadedStop(where string) string {
	return "main.ts:" + where + ": stage 0 can't lower an overloaded function as a value yet"
}

// neverRestAgrees lowers source as a file with extension, agrees with Node on the JavaScript backend, and
// builds it natively, under the sanitizers, wanting want on its stdout, what Node prints.
func neverRestAgrees(test *testing.T, source, extension, want string) {
	test.Helper()
	program := lowersAndAgreesWithNodeAs(test, source, extension)
	if code, stdout, stderr := brandedNative(test, program); code != 0 || stdout != want {
		test.Fatalf("native: exit %d, stdout %q, stderr %q; want %q, as Node prints", code, stdout, stderr, want)
	}
}

// neverRestStops lowers source as main.ts and wants main's NotYet, its whole text ending want.
func neverRestStops(test *testing.T, source, want string) {
	test.Helper()
	_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	var notYet *NotYet
	if !errors.As(lowerSourceAsError, &notYet) || !strings.HasSuffix(notYet.Error(), want) {
		test.Fatalf("got %v, want an error ending %q", lowerSourceAsError, want)
	}
}

// Pins 1, 1b and 10: tsc's shape, the mark handed through two levels of `mark || f` into fail's
// never-rest parameter, lowers and agrees on both backends, the hole's failure caught with the mark
// present; in .ts and .a without asserts signatures; and through Error.captureStackTrace(e, mark ||
// fail), tsc's own fail, which evaluates its arguments and nothing else. With tsc's asserts signatures,
// the marker takes the value and lowering goes on to the predicates: assertIsDefined is proven by its body,
// since its failing branch calls fail, a function declaration that never returns (#8n7eet3), so the next
// stop is assertEachIsDefined's own asserts overload, which R-T80 judges and stops at its implementation
// (Home, 8a93675, moved from assertIsDefined's line by #8n7eet3).
func TestNeverRestMarkerLowersTscShape(test *testing.T) {
	test.Parallel()
	const want = "ok\na hole (marked)\nafter\n"
	test.Run("ts", func(test *testing.T) {
		test.Parallel()
		neverRestAgrees(test, neverRestTscA+neverRestTscRun, ".ts", want)
	})
	test.Run("ts asserts", func(test *testing.T) {
		test.Parallel()
		neverRestStops(
			test,
			neverRestTsc+neverRestTscRun,
			"main.ts:17:1: stage 0 can't lower checked predicate overload target Node yet",
		)
	})
	test.Run("a", func(test *testing.T) {
		test.Parallel()
		neverRestAgrees(test, neverRestTscA+neverRestTscRun, ".a", want)
	})
	test.Run("captureStackTrace", func(test *testing.T) {
		test.Parallel()
		neverRestAgrees(test, "import 'node:process';\n"+
			"type AnyFunction = (...args: never[]) => void;\n"+
			"function fail(message: string, mark?: AnyFunction): never {\n"+
			"\tconst e = new Error(message);\n"+
			"\tError.captureStackTrace(e, mark || fail);\n"+
			"\tthrow e;\n"+
			"}\n"+
			"function check(value: number | undefined, mark?: AnyFunction): void {\n"+
			"\tif (value === undefined) {\n"+
			"\t\tfail('missing', mark || check);\n"+
			"\t}\n"+
			"}\n"+
			"check(1);\n"+
			"try {\n"+
			"\tcheck(undefined);\n"+
			"} catch (error) {\n"+
			"\tif (error instanceof Error) {\n"+
			"\t\tconsole.log(error.message);\n"+
			"\t}\n"+
			"}\n"+
			"console.log('done');\n", ".ts", "missing\ndone\n")
	})
}

// Pin 2: a marker is === to every read of its own function and to no other's. f, an overload set, and
// h, a plain function, are both proven, each its own marker.
func TestNeverRestMarkerIdentity(test *testing.T) {
	test.Parallel()
	neverRestAgrees(test, neverRestOverloaded+
		"function h(): void {\n"+
		"\tconsole.log('h');\n"+
		"}\n"+
		"function g(mark?: AnyFunction): void {\n"+
		"\tconsole.log(String(mark === f));\n"+
		"\tconsole.log(String(mark !== h));\n"+
		"}\n"+
		"g(f);\n"+
		"g(h);\n"+
		"g();\n"+
		"f('called');\n"+
		"h();\n", ".ts", "true\ntrue\nfalse\nfalse\nfalse\ntrue\ncalled\nh\n")
}

// Pin 6: a two-function cycle handing the mark back and forth proves, each parameter answering yes where
// the walk reaches it again (the greatest fixpoint), and agrees.
func TestNeverRestMarkerCycleProves(test *testing.T) {
	test.Parallel()
	neverRestAgrees(test, "type AnyFunction = (...args: never[]) => void;\n"+
		"function a(n: number, mark?: AnyFunction): void {\n"+
		"\tif (n <= 0) {\n"+
		"\t\tconsole.log(String(mark === a) + ' ' + String(mark === b));\n"+
		"\t\treturn;\n"+
		"\t}\n"+
		"\tb(n - 1, mark || a);\n"+
		"}\n"+
		"function b(n: number, mark?: AnyFunction): void {\n"+
		"\tif (n <= 0) {\n"+
		"\t\tconsole.log(String(mark === a) + ' ' + String(mark === b));\n"+
		"\t\treturn;\n"+
		"\t}\n"+
		"\ta(n - 1, mark || b);\n"+
		"}\n"+
		"a(3);\n"+
		"b(2);\n"+
		"a(0);\n", ".ts", "true false\nfalse true\nfalse false\n")
}

// Pin 7: an overload set exported from one module and read as a value in another, into a never-rest
// parameter there, proves across modules, since its reads are found by symbol, through the import, and
// agrees. The same function also stored in a local by the second module keeps main's road, which stops
// at its first value read, in check's body.
func TestNeverRestMarkerAcrossModules(test *testing.T) {
	test.Parallel()
	const library = "export type AnyFunction = (...args: never[]) => void;\n" +
		"export function stamp(): void;\n" +
		"export function stamp(label: string): void;\n" +
		"export function stamp(label?: string): void {\n" +
		"\tconsole.log(label ?? 'stamp');\n" +
		"}\n"
	const check = "import { stamp, type AnyFunction } from './library.ts';\n" +
		"function check(mark?: AnyFunction): void {\n" +
		"\tconsole.log(String(mark === stamp));\n" +
		"}\n"
	test.Run("proven", func(test *testing.T) {
		test.Parallel()
		directory := test.TempDir()
		for name, source := range map[string]string{
			"library.ts": library,
			"main.ts":    check + "check(stamp);\ncheck();\nstamp('called');\n",
		} {
			if writeError := os.WriteFile(filepath.Join(directory, name), []byte(source), 0o644); writeError != nil {
				test.Fatal(writeError)
			}
		}
		program := agreeEntry(test, filepath.Join(directory, "main.ts"), nil, 0, nil, nil)
		if code, stdout, stderr := brandedNative(test, program); code != 0 || stdout != "true\nfalse\ncalled\n" {
			test.Fatalf("native: exit %d, stdout %q, stderr %q", code, stdout, stderr)
		}
	})
	test.Run("stored", func(test *testing.T) {
		test.Parallel()
		_, lowerModulesError := lowerModules(test, map[string]string{
			"library.ts": library,
			"main.ts":    check + "const held: AnyFunction = stamp;\ncheck(stamp);\ncheck(held);\n",
		})
		var notYet *NotYet
		if want := neverRestOverloadedStop(
			"3:30",
		); !errors.As(lowerModulesError, &notYet) || !strings.HasSuffix(notYet.Error(), want) {
			test.Fatalf("got %v, want an error ending %q", lowerModulesError, want)
		}
	})
}

// Pin 8: a one-signature generic passed only into never-rest parameters, and called directly, lowers
// and agrees, where main stopped without a concrete contextual signature; and its === isn't the
// identity stop for specialized generic function values (hasGenericFunctionValues), since a marker is
// one closure, never an instance.
func TestNeverRestMarkerOneSignatureGeneric(test *testing.T) {
	test.Parallel()
	neverRestAgrees(test, "interface Node {\n"+
		"\treadonly kind: number;\n"+
		"}\n"+
		"type AnyFunction = (...args: never[]) => void;\n"+
		"function each<T extends Node>(value: readonly T[]): void {\n"+
		"\tfor (const v of value) {\n"+
		"\t\tconsole.log(String(v.kind));\n"+
		"\t}\n"+
		"}\n"+
		"function same(mark?: AnyFunction): boolean {\n"+
		"\treturn mark === each;\n"+
		"}\n"+
		"console.log(String(same(each)));\n"+
		"console.log(String(same()));\n"+
		"each([{ kind: 3 }]);\n", ".ts", "true\nfalse\n3\n")
}

// neverRestCalledThroughSlot is pin 3's program: f handed to a never-rest parameter that's called with
// no arguments. run's body is lowered before g's, so main's stop is at f's value.
const neverRestCalledThroughSlot = neverRestOverloaded +
	"function run(): void {\n" +
	"\tg(f);\n" +
	"}\n" +
	"function g(mark: AnyFunction): void {\n" +
	"\tmark();\n" +
	"}\n" +
	"run();\n" +
	"console.log('reached');\n"

// Pins 3, 4, 5 and 9: a use off the proof's list keeps main's road for every read of the function, and
// main's stop at its first value read: a call through the never-rest parameter, a variable, a field, an
// ordinary function slot, typeof or .length through the parameter, and the parameter captured by an arrow
// that hands it on (Language's untried shape on 9f8cfe3d), since a captured parameter answers no.
func TestNeverRestMarkerOffListKeepsMainsStop(test *testing.T) {
	test.Parallel()
	const optional = "function g(mark?: AnyFunction): void {\n" +
		"\tconsole.log(String(mark === undefined));\n" +
		"}\n"
	for _, probe := range []struct{ name, source, where string }{
		{"called through the slot", neverRestCalledThroughSlot, "8:4"},
		{"a variable", neverRestOverloaded + optional + "const k: AnyFunction = f;\ng(f);\ng(k);\n", "10:24"},
		{"a field", neverRestOverloaded + optional + "const o = { m: f };\ng(f);\ng(o.m);\n", "10:16"},
		{"an ordinary slot", neverRestOverloaded +
			"interface Node {\n\treadonly kind: number;\n}\n" +
			"function visitAll(visit: (value: readonly Node[]) => void): void {\n\tvisit([]);\n}\n" +
			optional +
			"visitAll(f);\ng(f);\n", "16:10"},
		{
			"typeof through the parameter",
			neverRestOverloaded +
				"function run(): void {\n\tg(f);\n}\nfunction g(mark?: AnyFunction): void {\n\tconsole.log(typeof mark);\n}\nrun();\n",
			"8:4",
		},
		{
			"the parameter captured by an arrow",
			neverRestOverloaded +
				"function run(): void {\n\tg(f);\n}\nfunction h(mark?: AnyFunction): void {\n\tconsole.log(String(mark === undefined));\n}\nfunction g(mark: AnyFunction): void {\n\tconst later = (): void => {\n\t\th(mark);\n\t};\n\tlater();\n}\nrun();\n",
			"8:4",
		},
		{
			"length through the parameter",
			neverRestOverloaded +
				"function run(): void {\n\tg(f);\n}\nfunction g(mark: AnyFunction): void {\n\tconsole.log(String(mark.length));\n}\nrun();\n",
			"8:4",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			neverRestStops(test, probe.source, neverRestOverloadedStop(probe.where))
		})
	}
}

// Pin 4, its shorthand: a function also read as { h } keeps main's road, so the forwarder the shorthand
// makes is the value check is handed too, and === agrees with Node. Were the shorthand missed by the
// proof, check would be handed a marker and print false.
func TestNeverRestMarkerShorthandKeepsForwarder(test *testing.T) {
	test.Parallel()
	neverRestAgrees(test, "type AnyFunction = (...args: never[]) => void;\n"+
		"function h(): void {\n"+
		"\tconsole.log('h');\n"+
		"}\n"+
		"const o = { h };\n"+
		"function check(mark?: AnyFunction): void {\n"+
		"\tconsole.log(String(mark === o.h));\n"+
		"}\n"+
		"check(h);\n"+
		"o.h();\n", ".ts", "true\nh\n")
}

// Pin 11: the binding's own pin. tsc's assertEachIsDefined stored in a variable, which the proof answers
// no for, keeps main's road, and stops past the binding, which reads never for the never-rest slot
// (lowering_type_argument_bindings.go), rather than at a type argument that can't be read.
func TestNeverRestMarkerBindingReadsNever(test *testing.T) {
	test.Parallel()
	// Pinned whole, words and place (Diagnostics' should on 2848eb81): past the binding, and past the body's
	// element read, which decodes an unknown[] element by its storage since #v6st7tf, the body stops at
	// mark || assertEachIsDefined, the overloaded function read as a value.
	neverRestStops(
		test,
		neverRestTsc+"const m: AnyFunction = assertEachIsDefined;\nconsole.log(String(m === assertEachIsDefined));\n",
		"main.ts:20:39: stage 0 can't lower an overloaded function as a value yet",
	)
}

// The fence behind the proof: a call that ever reaches a marker runs its stub, which panics in its own
// words, naming its function and where it's declared, and exits 70 on both backends, never the
// declaration's body. No program the proof admits can call a marker (a call of a followed parameter answers
// no, and callClosure stops any call through a never-rest slot), so the test makes the call itself: it
// lowers a program whose f is proven, then appends one direct call of f's marker to the end of Main. It runs
// on every run, with no mutant, so the census never sees it skip (Compiler's ask on chg_m9fbfx1v's red).
func TestNeverRestMarkerFence(test *testing.T) {
	test.Parallel()
	program, lowerSourceAsError := lowerSourceAs(test, neverRestOverloaded+
		"function g(mark?: AnyFunction): void {\n\tconsole.log(String(mark === undefined));\n}\ng(f);\n", ".ts")
	if lowerSourceAsError != nil {
		test.Fatalf("f only goes into a never-rest slot, so it lowers as its marker: %v", lowerSourceAsError)
	}
	marker, held := -1, -1
	for index, function := range program.Functions {
		if function.Name == "f_identity_marker" {
			marker = index
		}
	}
	for index, local := range program.Locals {
		if local.Name == "identity_marker" && local.Global {
			held = index
		}
	}
	if marker < 0 || held < 0 {
		test.Fatalf("no marker for f: function %d, global %d", marker, held)
	}
	call := ir.Evaluate{Value: ir.CallClosure{
		Closure: ir.Read{Local: held, Of: ir.Closure},
		Direct:  marker + 1,
		Returns: program.Functions[marker].Returns,
	}}
	program.Main = append(program.Main, call)
	if count := len(program.MainModules); count > 0 {
		program.MainModules[count-1].Statements++
	}
	// The stub names its function and where it's declared: f's implementation, main.ts:4:10.
	const panicked = "adamic: panic: the identity marker for f ("
	const declared = "main.ts:4:10) was called; it stands for a function that is only ever passed as a mark"
	generated := filepath.Join(test.TempDir(), "generated.mjs")
	if writeError := os.WriteFile(generated, []byte(javascript.JavaScript(program)), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	if got := runAgreementNode(test, generated); got.code != 70 ||
		!strings.Contains(string(got.stderr), panicked) ||
		!strings.Contains(string(got.stderr), declared) ||
		string(got.stdout) != "false\n" {
		test.Fatalf(
			"JavaScript backend: exit %d, stdout %q, stderr %q; want g's false, then exit 70, %q and %q",
			got.code,
			got.stdout,
			got.stderr,
			panicked,
			declared,
		)
	}
	if code, stdout, stderr := brandedNative(
		test,
		program,
	); code != 70 || !strings.Contains(stderr, panicked) || !strings.Contains(stderr, declared) || stdout != "false\n" {
		test.Fatalf(
			"native: exit %d, stdout %q, stderr %q; want g's false, then exit 70, %q and %q",
			code,
			stdout,
			stderr,
			panicked,
			declared,
		)
	}
}

// neverRestNamespace is tsc's shape as debug.ts declares it, inside namespace Debug, read bare inside the
// namespace and as Debug.f outside it, without asserts signatures so it lowers whole.
const neverRestNamespace = "interface Node {\n" +
	"\treadonly kind: number;\n" +
	"}\n" +
	"type AnyFunction = (...args: never[]) => void;\n" +
	"namespace Debug {\n" +
	"\texport function fail(message: string, mark?: AnyFunction): never {\n" +
	"\t\tif (mark === undefined) {\n" +
	"\t\t\tthrow new Error(message);\n" +
	"\t\t}\n" +
	"\t\tthrow new Error(message + ' (marked)');\n" +
	"\t}\n" +
	"\texport function assertIsDefined<T>(value: T, message?: string, mark?: AnyFunction): void {\n" +
	"\t\tif (value === undefined) {\n" +
	"\t\t\tfail(message ?? 'undefined', mark || assertIsDefined);\n" +
	"\t\t}\n" +
	"\t}\n" +
	"\texport function assertEachIsDefined<T extends Node>(value: readonly T[], message?: string, mark?: " +
	"AnyFunction): void;\n" +
	"\texport function assertEachIsDefined<T>(value: readonly T[], message?: string, mark?: AnyFunction): void;\n" +
	"\texport function assertEachIsDefined<T>(value: readonly T[], message?: string, mark?: AnyFunction): void {\n" +
	"\t\tfor (const v of value) {\n" +
	"\t\t\tassertIsDefined(v, message, mark || assertEachIsDefined);\n" +
	"\t\t}\n" +
	"\t}\n" +
	"}\n"

// neverRestNamespaceRun is neverRestTscRun through Debug's qualified names.
const neverRestNamespaceRun = "const nodes: readonly Node[] = [{ kind: 1 }, { kind: 2 }];\n" +
	"Debug.assertEachIsDefined(nodes);\n" +
	"console.log('ok');\n" +
	"const holes: readonly (Node | undefined)[] = [{ kind: 1 }, undefined];\n" +
	"try {\n" +
	"\tDebug.assertEachIsDefined(holes, 'a hole');\n" +
	"} catch (error) {\n" +
	"\tif (error instanceof Error) {\n" +
	"\t\tconsole.log(error.message);\n" +
	"\t}\n" +
	"}\n" +
	"console.log('after');\n"

// neverRestStopsSaying wants err to be a NotYet whose text ends want, its place and its words (Diagnostics'
// note on 2848eb81: a stop that lost its place still holds its words).
func neverRestStopsSaying(test *testing.T, sourceError error, want string) {
	test.Helper()
	var notYet *NotYet
	if !errors.As(sourceError, &notYet) || !strings.HasSuffix(notYet.Error(), want) {
		test.Fatalf("got %v, want a NotYet ending %q", sourceError, want)
	}
}

// tsc's own place for the helpers, namespace Debug (stage3's adapted debug.ts:26): a member of a
// namespace declared at a file's top level is a root too, its bare reads inside the namespace taking the
// marker and its qualified calls outside it staying calls, and it lowers and agrees (Lower's question on
// 4e89ac5, which found the proof answering no for the real root).
func TestNeverRestMarkerNamespaceMember(test *testing.T) {
	test.Parallel()
	neverRestAgrees(test, neverRestNamespace+neverRestNamespaceRun, ".ts", "ok\na hole (marked)\nafter\n")
}

// Lower's must on 4e89ac5: a read the reference index doesn't see would lower on the ordinary road beside
// the marker, so === would split from Node's. Every such read is NotYet or seen, through the namespace
// object or the module's. A member by a computed name, D['f'], reads the object itself, so it stops in the
// refusal pass (Home, dfc2f63), now as a namespace value read by a computed name (#67jk7wq). The program
// namespace read as a value has an object since #67jk7wq, and its all.f is a read of f the index sees: not
// a call, so f is no marker, and the program lowers on the ordinary road with g's mark an ordinary value.
// The module object as a value stays NotYet. Each program also reads the function into a never-rest slot,
// so only those stand between it and a marker beside a forwarder.
func TestNeverRestMarkerUnseenReadsStop(test *testing.T) {
	test.Parallel()
	const slot = "function g(mark?: AnyFunction): void {\n\tconsole.log(String(mark === undefined));\n}\n"
	test.Run("a namespace member by a computed name", func(test *testing.T) {
		test.Parallel()
		_, lowerSourceAsError := lowerSourceAs(
			test,
			"type AnyFunction = (...args: never[]) => void;\n"+
				slot+
				"namespace D {\n\texport function f(): void {}\n\texport function run(): void {\n\t\tg(f);\n\t}\n}\nD.run();\nconsole.log(String(D['f'] === undefined));\n",
			".ts",
		)
		neverRestStopsSaying(
			test,
			lowerSourceAsError,
			"main.ts:12:20: stage 0 can't lower a namespace value seen as a receiver read by a computed name yet",
		)
	})
	test.Run("a namespace object as a value", func(test *testing.T) {
		test.Parallel()
		neverRestAgrees(
			test,
			"type AnyFunction = (...args: never[]) => void;\n"+
				slot+
				"namespace D {\n\texport function f(): void {}\n\texport function run(): void {\n\t\tg(f);\n\t}\n}\nD.run();\nconst all = D;\nconsole.log(String(all.f === undefined));\n",
			".ts",
			"false\nfalse\n",
		)
	})
	const library = "export type AnyFunction = (...args: never[]) => void;\nexport function f(): void {}\n"
	const user = "import * as D from './library.ts';\nimport { f, type AnyFunction } from './library.ts';\n" + slot
	test.Run("a module member by a computed name", func(test *testing.T) {
		test.Parallel()
		_, lowerModulesError := lowerModules(
			test,
			map[string]string{"library.ts": library, "main.ts": user + "g(f);\nconsole.log(String(D['f'] === f));\n"},
		)
		neverRestStopsSaying(
			test,
			lowerModulesError,
			"main.ts:7:20: stage 0 can't lower an ESM namespace object used as a value; use qualified live bindings yet",
		)
	})
	test.Run("a module object as a value", func(test *testing.T) {
		test.Parallel()
		_, lowerModulesError := lowerModules(test, map[string]string{
			"library.ts": library,
			"main.ts":    user + "g(f);\nconst all = D;\nconsole.log(String(all.f === f));\n",
		})
		neverRestStopsSaying(
			test,
			lowerModulesError,
			"main.ts:7:13: stage 0 can't lower an ESM namespace object used as a value; use qualified live bindings yet",
		)
	})
}
