package lower

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
)

// profilerDeclaration is performance.ts's line 15 in tsc, the onProfilerEvent row's declaration
// (go/compiler/load/host_bindings.json), Absent on every target.
const profilerDeclaration = "declare let onProfilerEvent: ((eventName: string) => void) | undefined;\n"

// profilerDeadRead is the panic hostBindingDeadRead puts where onProfilerEvent's guard proves a read dead.
const profilerDeadRead = "compiler bug: the typeof guard of onProfilerEvent, a host binding absent on every target, was taken"

// profilerModules is a program whose performance.ts declares onProfilerEvent on line 1 and holds body
// in run(name), from line 3, which main.ts calls.
func profilerModules(body string) map[string]string {
	return map[string]string{
		"performance.ts": profilerDeclaration + "export function run(name: string): void {\n" + body + "}\n",
		"main.ts":        "import { run } from './performance.ts';\nrun('one');\nconsole.log('ran');\n",
	}
}

// An Absent host binding lowers by its row (lowering_host_bindings.go): typeof is the constant "undefined", and a
// read lowers only in the three dominating shapes, tsc's own if among them, each as the unreachable
// placeholder. The oracle holds what these run to on every backend (go/tests/oracle/host_bindings_test.go).
func TestHostBindingAbsentLowersUnderItsGuard(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, body string }{
		{"tsc's if", "\tif (typeof onProfilerEvent === \"function\") {\n\t\tonProfilerEvent(name);\n\t}\n"},
		{
			"an if without a block, testing !== \"undefined\"",
			"\tif (typeof onProfilerEvent !== \"undefined\") onProfilerEvent(name);\n",
		},
		{
			"an if inside the guarded branch",
			"\tif (typeof onProfilerEvent === \"function\") {\n\t\tif (name.length > 0) {\n\t\t\tonProfilerEvent(name);\n\t\t}\n\t}\n",
		},
		{"&& as a statement", "\ttypeof onProfilerEvent === \"function\" && onProfilerEvent(name);\n"},
		{
			"&& as a boolean",
			"\tconst long = typeof onProfilerEvent === \"function\" && onProfilerEvent.length > 0;\n\tconsole.log(String(long));\n",
		},
		{
			"?:",
			"\tconst count = typeof onProfilerEvent !== \"undefined\" ? onProfilerEvent.length : -1;\n\tconsole.log(String(count));\n",
		},
		{
			"parentheses around the guard",
			"\tif ((typeof (onProfilerEvent) === \"function\")) {\n\t\tonProfilerEvent(name);\n\t}\n",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			program, lowerModulesError := lowerModules(test, profilerModules(probe.body))
			if lowerModulesError != nil {
				test.Fatalf("want it to lower, got %v", lowerModulesError)
			}
			if !slices.Contains(program.Strings, profilerDeadRead) {
				test.Errorf(
					"no unreachable placeholder for the guarded read among the program's strings %q",
					program.Strings,
				)
			}
		})
	}
	test.Run("typeof alone", func(test *testing.T) {
		test.Parallel()
		program, lowerModulesError := lowerModules(
			test,
			profilerModules("\tconsole.log(typeof onProfilerEvent + name);\n"),
		)
		if lowerModulesError != nil {
			test.Fatalf("want it to lower, got %v", lowerModulesError)
		}
		if !slices.Contains(program.Strings, "undefined") {
			test.Errorf("typeof isn't the constant \"undefined\": strings %q", program.Strings)
		}
	})
}

// Every shape the ruling leaves out stops as not yet at the read, never folded: ||, an early return, a
// negated guard, a guard bound to a local, a guard in a called function, and the else branch of a test
// for "undefined". Mutant (go/tests/oracle/testdata/host_bindings/mutants.md, (a)): hostBindingDominated
// admits a read with no guard, and these lower, or stop elsewhere, instead.
// Ruling: Adamic.md#modules.host-bindings.
func TestHostBindingReadsOutsideTheirGuardAreNotYet(test *testing.T) {
	test.Parallel()
	const stop = "stage 0 can't lower a read of onProfilerEvent, a host binding absent on every target, outside the then-branch of if, the right of && or the true arm of ?: under a typeof guard that proves it dead, yet"
	for _, probe := range []struct{ name, body, where string }{
		{"||", "\ttypeof onProfilerEvent !== \"function\" || onProfilerEvent(name);\n", "performance.ts:3:43"},
		{
			"an early return",
			"\tif (typeof onProfilerEvent !== \"function\") {\n\t\treturn;\n\t}\n\tonProfilerEvent(name);\n",
			"performance.ts:6:2",
		},
		{
			"a negated guard",
			"\tif (!(typeof onProfilerEvent === \"undefined\")) {\n\t\tonProfilerEvent(name);\n\t}\n",
			"performance.ts:4:3",
		},
		{
			"a guard bound to a local",
			"\tconst present = typeof onProfilerEvent === \"function\";\n\tif (present) {\n\t\tonProfilerEvent(name);\n\t}\n",
			"performance.ts:5:3",
		},
		{
			"a guard in a called function",
			"\tif (present()) {\n\t\tonProfilerEvent?.(name);\n\t}\n}\nfunction present(): boolean {\n\treturn typeof onProfilerEvent === \"function\";\n",
			"performance.ts:4:3",
		},
		{
			"the else branch of a test for undefined",
			"\tif (typeof onProfilerEvent === \"undefined\") {\n\t\treturn;\n\t} else {\n\t\tonProfilerEvent(name);\n\t}\n",
			"performance.ts:6:3",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerModulesError := lowerModules(test, profilerModules(probe.body))
			var notYet *NotYet
			if !errors.As(lowerModulesError, &notYet) ||
				!strings.HasSuffix(lowerModulesError.Error(), probe.where+": "+stop) {
				test.Errorf("got %v, want %s: %s", lowerModulesError, probe.where, stop)
			}
		})
	}
}

// A guard is matched to the table's declaration by symbol, never by name: a local that shadows a host
// binding's name is judged as the local (Language's condition 2 on #00qn5az). Mutant (c), restated on
// cli/tracing-process-row-1: hostBindingOf takes the first row of the read's name, never the row of the
// declaration its symbol is, and the parameter's guarded call becomes the placeholder.
func TestHostBindingShadowingLocalIsTheLocal(test *testing.T) {
	test.Parallel()
	test.Run("a parameter named onProfilerEvent beside the declaration", func(test *testing.T) {
		test.Parallel()
		program, lowerModulesError := lowerModules(test, map[string]string{
			"performance.ts": profilerDeclaration +
				"export function run(onProfilerEvent: ((eventName: string) => void) | undefined, name: string): void {\n\tif (typeof onProfilerEvent === \"function\") {\n\t\tonProfilerEvent(name);\n\t}\n}\n",
			"main.ts": "import { run } from './performance.ts';\nrun((eventName: string): void => {\n\tconsole.log(eventName);\n}, 'fired');\n",
		})
		if lowerModulesError != nil {
			test.Fatalf("want it to lower, got %v", lowerModulesError)
		}
		if slices.Contains(program.Strings, profilerDeadRead) {
			test.Error("the parameter's guarded call lowered as the host binding's unreachable placeholder")
		}
	})
	test.Run("a local named performance", func(test *testing.T) {
		test.Parallel()
		if _, lowerModulesError := lowerModules(test, map[string]string{
			"main.ts": "const performance = { now(): number { return 1; } };\nconsole.log(String(typeof performance === \"object\" && performance.now() > 0));\n",
		}); lowerModulesError != nil {
			test.Fatalf("want it to lower as the local, got %v", lowerModulesError)
		}
	})
}

// Nothing in the program may define a host binding's name (Language's condition 1 on #00qn5az): a write
// to a `declare let` is refused, and so is a write through the global object whose key names a row, by
// property or by element, or whose key could name one. The global object is judged by its type, typeof
// globalThis, through any name: globalThis, a parameter of that type, globalThis.globalThis and Node's
// global, and through a union or intersection holding it, a type parameter constrained to it, or an arm
// of ?: that is it even where the checker reduced the union away (other's type a supertype of it). An
// alias of it stops before, as the global object as a value (lowering_global_object.go). Mutants (e), (f) and
// (g), go/tests/oracle/testdata/host_bindings/mutants.md: the receiver judged by its spelling again, by
// its type's own symbol alone, and without its operands.
// Ruling: Adamic.md#modules.host-bindings.
func TestHostBindingWritesAreRefused(test *testing.T) {
	test.Parallel()
	const fix = "a host binding is the host's to define, and nothing in the program may; keep the value in a variable of your own"
	for _, probe := range []struct {
		name    string
		modules map[string]string
		want    string
	}{
		{"a write to the declare let", profilerModules(
			"\tonProfilerEvent = (eventName: string): void => {\n\t\tconsole.log(eventName + name);\n\t};\n",
		), "performance.ts:3:2: Adamic 0.1 refuses a write to the host binding onProfilerEvent; " + fix},
		{
			"globalThis.process",
			map[string]string{"main.ts": "import process from 'node:process';\nglobalThis.process = process;\n"},
			"main.ts:2:1: Adamic 0.1 refuses a write through globalThis to the host binding process; " + fix,
		},
		{"globalThis['performance']", map[string]string{
			"main.ts": "import { performance } from 'node:perf_hooks';\nglobalThis['performance'] = performance;\n",
		}, "main.ts:2:1: Adamic 0.1 refuses a write through globalThis to the host binding performance; " + fix},
		{"a parameter of the global object's type", map[string]string{
			"main.ts": "import process from 'node:process';\nfunction put(host: typeof globalThis): void {\n\thost.process = process;\n}\nput(globalThis);\n",
		}, "main.ts:3:2: Adamic 0.1 refuses a write through globalThis to the host binding process; " + fix},
		{"globalThis.globalThis", map[string]string{
			"main.ts": "import process from 'node:process';\nglobalThis.globalThis.process = process;\n",
		}, "main.ts:2:1: Adamic 0.1 refuses a write through globalThis to the host binding process; " + fix},
		{
			"Node's global",
			map[string]string{"main.ts": "import process from 'node:process';\nglobal.process = process;\n"},
			"main.ts:2:1: Adamic 0.1 refuses a write through globalThis to the host binding process; " + fix,
		},
		{"a union with the global object", map[string]string{
			"main.ts": "import process from 'node:process';\nconst other: { process: typeof process; tag: string } = { process, tag: 'other' };\n(process.argv.length > 9 ? globalThis : other).process = process;\n",
		}, "main.ts:3:1: Adamic 0.1 refuses a write through globalThis to the host binding process; " + fix},
		{"a union the checker reduces to its other member", map[string]string{
			"main.ts": "import process from 'node:process';\nconst other: { process: typeof process } = { process };\n(process.argv.length > 9 ? globalThis : other).process = other.process;\n",
		}, "main.ts:3:1: Adamic 0.1 refuses a write through globalThis to the host binding process; " + fix},
		{"an intersection with the global object", map[string]string{
			"main.ts": "const fire = (eventName: string): void => {\n\tconsole.log(eventName);\n};\n(globalThis as typeof globalThis & { onProfilerEvent?: (eventName: string) => void }).onProfilerEvent = fire;\n",
		}, "main.ts:4:1: Adamic 0.1 refuses a write through globalThis to the host binding onProfilerEvent; " + fix},
		{"a parameter of a union with the global object", map[string]string{
			"main.ts": "import process from 'node:process';\nfunction put(host: typeof globalThis | { process: typeof process; tag: string }): void {\n\thost.process = process;\n}\nput(globalThis);\n",
		}, "main.ts:3:2: Adamic 0.1 refuses a write through globalThis to the host binding process; " + fix},
		{"a parameter of an intersection with the global object", map[string]string{
			"main.ts": "const fire = (eventName: string): void => {\n\tconsole.log(eventName);\n};\nfunction put(host: typeof globalThis & { onProfilerEvent?: (eventName: string) => void }): void {\n\thost.onProfilerEvent = fire;\n}\nput(globalThis);\n",
		}, "main.ts:5:2: Adamic 0.1 refuses a write through globalThis to the host binding onProfilerEvent; " + fix},
		{"a type parameter constrained to the global object", map[string]string{
			"main.ts": "import process from 'node:process';\nfunction put<G extends typeof globalThis>(host: G): void {\n\thost.process = process;\n}\nput(globalThis);\n",
		}, "main.ts:3:2: Adamic 0.1 refuses a write through globalThis to the host binding process; " + fix},
		{"globalThis[key]", map[string]string{
			"main.ts": "import process from 'node:process';\nconst key: 'process' | 'performance' = process.argv.length > 9 ? 'process' : 'performance';\ndelete globalThis[key];\n",
		}, "main.ts:3:8: Adamic 0.1 refuses a write through globalThis whose key may name a host binding; " + fix},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerModulesError := lowerModules(test, probe.modules)
			var refused *Refused
			if !errors.As(lowerModulesError, &refused) || !strings.HasSuffix(lowerModulesError.Error(), probe.want) {
				test.Errorf("got %v, want %s", lowerModulesError, probe.want)
			}
		})
	}
	// globalThis.onProfilerEvent can't be written in a program the checker passes: every Adamic file is a
	// module (load.go's ModuleDetection), so a declare let is the module's, never a property of globalThis.
	directory := test.TempDir()
	main := filepath.Join(directory, "performance.ts")
	if writeError := os.WriteFile(main, []byte(
		profilerDeclaration+
			"globalThis.onProfilerEvent = (eventName: string): void => {\n\tconsole.log(eventName);\n};\n",
	), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	if _, loadError := load.Load([]string{main}); loadError == nil || !strings.Contains(
		loadError.Error(),
		"performance.ts:2:12: error TS7017: Element implicitly has an 'any' type because type 'typeof globalThis' has no index signature.",
	) {
		test.Errorf("Load: got %v, want the checker's error that globalThis has no onProfilerEvent", loadError)
	}
}

// A declaration the table doesn't name, exactly, stays refused as an ambient value declaration: another
// type, another file, another keyword, an exported one, and one beside a declarator the table names. A
// row is its name in its file, so tracing.ts's process declaration is judged in core.ts by core.ts's row,
// whose type text it isn't, and in a file no row names by no row at all.
func TestHostBindingUnmatchedDeclarationIsRefused(test *testing.T) {
	test.Parallel()
	const refusal = "Adamic 0.1 refuses an ambient value declaration; define the values in a module and import them; use Adamic-generated platform bindings for host values"
	for _, probe := range []struct {
		name, file, source string
	}{
		{"another type", "core.ts", "declare const process: number;\nconsole.log(typeof process);\n"},
		{"another file", "main.ts", profilerDeclaration + "console.log(typeof onProfilerEvent);\n"},
		{
			"another keyword",
			"performance.ts",
			"declare var onProfilerEvent: ((eventName: string) => void) | undefined;\nconsole.log(typeof onProfilerEvent);\n",
		},
		{"exported", "performance.ts", "export " + profilerDeclaration + "console.log(typeof onProfilerEvent);\n"},
		{
			"beside an unnamed declarator",
			"performance.ts",
			"declare let onProfilerEvent: ((eventName: string) => void) | undefined, other: number;\nconsole.log(typeof onProfilerEvent);\n",
		},
		{
			"require of another type than core.ts's",
			"core.ts",
			"declare const require: (specifier: string) => unknown;\nconsole.log(typeof require);\n",
		},
		{"tracing.ts's process in core.ts", "core.ts", tracingProcessDeclaration + "console.log(typeof process);\n"},
		{
			"tracing.ts's process in a file no row names",
			"tracer.ts",
			tracingProcessDeclaration + "console.log(typeof process);\n",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			modules := map[string]string{probe.file: probe.source}
			if probe.file != "main.ts" {
				modules["main.ts"] = "import './" + probe.file + "';\n"
			}
			_, lowerModulesError := lowerModules(test, modules)
			var refused *Refused
			if !errors.As(lowerModulesError, &refused) ||
				!strings.HasSuffix(lowerModulesError.Error(), probe.file+":1:1: "+refusal) {
				test.Errorf("got %v, want %s:1:1: %s", lowerModulesError, probe.file, refusal)
			}
		})
	}
}

// tsc's core.ts declares require beside process and reads it only in isNodeLikeSystem's typeof test. Its
// row is Absent on every target, Node's answer under the oracle's module mode (Adamic on #baobab, Nov 8),
// so the declaration declares nothing, typeof is the constant "undefined", isNodeLikeSystem's test is
// false at run time, as it is on the oracle's Node, and a read under the guard is the unreachable
// placeholder. The oracle holds the run (TestHostBindingsHeldToNode
// and TestHostBindingsAgreeWithNode's node_like). Mutant (k), go/tests/oracle/testdata/host_bindings/
// mutants.md: the row removed, and the declaration is refused again as an ambient value declaration.
// Ruling: Adamic.md#modules.host-bindings.
func TestHostBindingRequireIsAbsent(test *testing.T) {
	test.Parallel()
	program, lowerModulesError := lowerModules(test, map[string]string{
		"core.ts": "declare const require: unknown;\nexport function isNodeLikeSystem(): boolean {\n\treturn typeof require !== \"undefined\";\n}\nexport function loader(): string {\n\tif (typeof require !== \"undefined\") {\n\t\treturn String(require);\n\t}\n\treturn \"no loader\";\n}\n",
		"main.ts": "import { isNodeLikeSystem, loader } from './core.ts';\nconsole.log(String(isNodeLikeSystem()));\nconsole.log(loader());\n",
	})
	if lowerModulesError != nil {
		test.Fatalf("want core.ts's require to lower by its row, got %v", lowerModulesError)
	}
	const deadRead = "compiler bug: the typeof guard of require, a host binding absent on every target, was taken"
	if !slices.Contains(program.Strings, deadRead) {
		test.Errorf(
			"no unreachable placeholder for require's guarded read among the program's strings %q",
			program.Strings,
		)
	}
}

// A build that declares one CommonJS bundle judges a row by Node's answer to the probe run as a CommonJS
// script (#93w9rtz). core.ts's require is Absent, Node's answer as an ES module, but "function" as a
// script, so the bundle build stops at its declaration rather than folding it Absent (WebAssembly's must
// on #00qn5az, #redxes2), and the reason names the answer. The rows whose two answers agree lower in the
// bundle build as they do in the ES build: onProfilerEvent Absent, and process and performance routed
// through their models (Compiler's read of #00qn5az's seam with #yewmv46: the routed rows are judged at
// the declaration before any read is routed). Every program lowers in the default ES build. Mutants (l)
// and (s), go/tests/oracle/testdata/host_bindings/mutants.md: hostBindingStopIn's format test dropped,
// and the bundle build lowers require as Absent, or its equality test, and require stops for its columns
// instead of naming both answers.
// Ruling: Adamic.md#modules.host-bindings.
func TestHostBindingRowsStopInACommonJsBundle(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, file, source, imports, want string }{
		{
			"core.ts's require",
			"core.ts",
			"declare const require: unknown;\nexport function isNodeLikeSystem(): boolean {\n\treturn typeof require !== \"undefined\";\n}\n",
			"",
			"core.ts:1:15: stage 0 can't lower the host binding require in a build declared one CommonJS bundle, where Node's typeof is \"function\" as a CommonJS script and \"undefined\" as an ES module (#93w9rtz), yet",
		},
		{
			"performance.ts's onProfilerEvent",
			"performance.ts",
			profilerDeclaration +
				"export function run(name: string): void {\n\tif (typeof onProfilerEvent === \"function\") {\n\t\tonProfilerEvent(name);\n\t}\n}\n",
			"",
			"",
		},
		// The routed rows' model exports are node:process's and node:perf_hooks', which the program has to load
		// (processModules).
		{
			"core.ts's process, a routed row",
			"core.ts",
			"declare const process: { nextTick?: unknown; browser?: unknown; } | undefined;\nconsole.log(typeof process);\n",
			"import 'node:process';\n",
			"",
		},
		{
			"tracing.ts's process, a routed row",
			"tracing.ts",
			"declare const process: { readonly pid: number };\nconsole.log(typeof process);\n",
			"import 'node:process';\n",
			"",
		},
		{
			"performanceCore.ts's performance, a routed row",
			"performanceCore.ts",
			"export interface Performance { now(): number; readonly timeOrigin: number; mark(name: string): void; measure(name: string, startMark?: string, endMark?: string): void; clearMeasures(name?: string): void; clearMarks(name?: string): void; }\ndeclare const performance: Performance | undefined;\nconsole.log(typeof performance);\n",
			"import 'node:perf_hooks';\n",
			"",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			directory := test.TempDir()
			for name, source := range map[string]string{
				probe.file: probe.source,
				"main.ts":  probe.imports + "import './" + probe.file + "';\n",
			} {
				if writeError := os.WriteFile(
					filepath.Join(directory, name),
					[]byte(source),
					0o644,
				); writeError != nil {
					test.Fatal(writeError)
				}
			}
			program, loadError := load.Load([]string{filepath.Join(directory, "main.ts")})
			if loadError != nil {
				test.Fatalf("Load: %v", loadError)
			}
			if _, lowerWithOptionsError := LowerWithOptions(
				context.Background(),
				program,
				Options{},
			); lowerWithOptionsError != nil {
				test.Fatalf("the ES build: want it to lower, got %v", lowerWithOptionsError)
			}
			_, lowerWithOptionsError := LowerWithOptions(
				context.Background(),
				program,
				Options{ModuleFormat: ModuleFormatCommonJsBundle},
			)
			if probe.want == "" {
				if lowerWithOptionsError != nil {
					test.Errorf(
						"the bundle build: want the row's CommonJS answer to admit it, got %v",
						lowerWithOptionsError,
					)
				}
				return
			}
			var notYet *NotYet
			if !errors.As(lowerWithOptionsError, &notYet) ||
				!strings.HasSuffix(lowerWithOptionsError.Error(), probe.want) {
				test.Errorf("the bundle build: got %v, want %s", lowerWithOptionsError, probe.want)
			}
		})
	}
}

// The bundle's judgment of one row, by the row alone (#93w9rtz): a row with no CommonJS answer stops,
// measured in ES module mode only, whatever its columns; a row whose two answers differ stops naming
// both, in either direction and when both are defined (Platforms' must: object as a module, function as
// a script); a row whose answers agree but whose columns don't give them stops naming the answer; and a
// row whose columns give it lowers as it does in the ES build, whose judgment never reads the CommonJS
// answer. Every table row is measured today, so these are table rows with an answer changed. Mutants (n),
// (o) and (s), go/tests/oracle/testdata/host_bindings/mutants.md: hostBindingStopIn's unmeasured test,
// columns test or equality test dropped, and that row lowers in the bundle.
func TestHostBindingStopInJudgesTheCommonJsAnswer(test *testing.T) {
	test.Parallel()
	rows, hostBindingsError := load.HostBindings()
	if hostBindingsError != nil {
		test.Fatal(hostBindingsError)
	}
	var process load.HostBinding
	var require load.HostBinding
	for _, row := range rows {
		switch {
		case row.Name == "process" && row.Declaration.File == "core.ts":
			process = row
		case row.Name == "require" && row.Declaration.File == "core.ts":
			require = row
		}
	}
	if process.Node.CommonJs != "object" || require.Node.CommonJs != "function" {
		test.Fatalf(
			"the table's core.ts rows answer %q and %q as CommonJS scripts, want \"object\" and \"function\"",
			process.Node.CommonJs,
			require.Node.CommonJs,
		)
	}
	unmeasured, absentAnswer, otherDefined, unclaimed := process, process, process, process
	unmeasured.Node.CommonJs = ""
	absentAnswer.Node.CommonJs = "undefined"
	// Both answers defined and different: the model was held to "object", and the bundle's Node says
	// "function" (Platforms' must on #93w9rtz).
	otherDefined.Node.CommonJs = "function"
	// Both answers "undefined", agreeing, and the columns Provided: only the columns test stops it.
	unclaimed.Node.TypeOf, unclaimed.Node.CommonJs = "undefined", "undefined"
	bundle, es := &lowering{moduleFormat: ModuleFormatCommonJsBundle}, &lowering{}
	for _, probe := range []struct {
		name  string
		judge *lowering
		row   load.HostBinding
		want  string
	}{
		{
			"unmeasured, bundle",
			bundle,
			unmeasured,
			"the host binding process in a build declared one CommonJS bundle, its row measured in ES module mode only (#redxes2),",
		},
		{"unmeasured, ES", es, unmeasured, ""},
		{
			"Absent columns, function",
			bundle,
			require,
			"the host binding require in a build declared one CommonJS bundle, where Node's typeof is \"function\" as a CommonJS script and \"undefined\" as an ES module (#93w9rtz),",
		},
		{"Absent columns, function, ES", es, require, ""},
		{
			"Provided columns, undefined",
			bundle,
			absentAnswer,
			"the host binding process in a build declared one CommonJS bundle, where Node's typeof is \"undefined\" as a CommonJS script and \"object\" as an ES module (#93w9rtz),",
		},
		{
			"Provided columns, object then function",
			bundle,
			otherDefined,
			"the host binding process in a build declared one CommonJS bundle, where Node's typeof is \"function\" as a CommonJS script and \"object\" as an ES module (#93w9rtz),",
		},
		{
			"Provided columns, undefined in both",
			bundle,
			unclaimed,
			"the host binding process in a build declared one CommonJS bundle, where Node's typeof is \"undefined\" and its columns don't give that (#93w9rtz),",
		},
		{"Provided columns, object", bundle, process, ""},
	} {
		if got := probe.judge.hostBindingStopIn(probe.row); got != probe.want {
			test.Errorf("%s: got %q, want %q", probe.name, got, probe.want)
		}
	}
}
