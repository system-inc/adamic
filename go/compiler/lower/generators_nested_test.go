package lower

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// S3a's nested generator lowers as a nested function does (Lower's term 1 on #qk8rztp S3a): it is
// bound with its siblings and hoisted, so a call written above its declaration lowers, and its call
// makes its frame through a carrier, direct to its function: from the parent, the parent's binding
// of it; from a sibling, the sibling's own closure; from an arrow in the parent, one made for the
// call. Each consumer takes it as a module generator's: a for-of over its call, the call as a
// statement, and a one-read Iterable<T> parameter's argument. Mutants: nestedGeneratorCall's
// ClosureSelf arm made a MakeClosure, and the sibling row goes red; generatorCallee's nested lookup
// dropped, and every consumer stops as a value road instead.
// Ruling: Adamic.md#functions.nested-function-lowering.
func TestNestedGeneratorsLower(test *testing.T) {
	test.Parallel()
	program, lowerSourceError := lowerSource(test, `function consume(items: Iterable<string>): string {
	let joined = '';
	for (const item of items) {
		joined += item;
	}
	return joined;
}
function host(seed: string): string {
	const early = consume(parts(1));
	function* parts(count: number): Generator<string, void, undefined> {
		for (let index = 0; index < count; index++) {
			yield seed + String(index);
		}
	}
	function sibling(): string {
		let joined = '';
		for (const part of parts(2)) {
			joined += part;
		}
		return joined;
	}
	const arrow = (): string => {
		let joined = '';
		for (const part of parts(3)) {
			joined += part;
		}
		return joined;
	};
	parts(4);
	return early + sibling() + arrow();
}
console.log(host('s'));
`)
	if lowerSourceError != nil {
		test.Fatal(lowerSourceError)
	}
	generator := -1
	for index, function := range program.Functions {
		if function.Name == "parts" {
			generator = index
		}
	}
	if generator < 0 {
		test.Fatal("no function parts")
	}
	parts := program.Functions[generator]
	if !parts.Generator ||
		!parts.Closure ||
		parts.NestedParent == 0 ||
		parts.Returns != ir.Generator ||
		parts.Yields != ir.String {
		test.Fatalf(
			"parts: Generator %t, Closure %t, NestedParent %d, Returns %d, Yields %d; want a nested closure making a Generator of strings",
			parts.Generator,
			parts.Closure,
			parts.NestedParent,
			parts.Returns,
			parts.Yields,
		)
	}
	carriers := map[string][]string{}
	record := func(owner string) func(node any) bool {
		return func(node any) bool {
			made, isMade := node.(ir.CallClosure)
			if !isMade || made.Returns != ir.Generator {
				return true
			}
			// Its target is read through ClosureTargets, as every reader of a call's targets must
			// (go/compiler/ir's call_targets_guard_test.go); its carrier is the one closure-shaped value
			// among its operands, since every argument here is a number.
			if targets := program.ClosureTargets(
				made,
			); targets.Unknown || len(targets.Functions) != 1 || targets.Functions[0] != generator {
				test.Errorf("%s: a Generator call to %v, want parts (%d) alone", owner, targets, generator)
			}
			found := []string{}
			walk(made, func(node any) bool {
				switch carrier := node.(type) {
				case ir.Read:
					if carrier.Of == ir.Closure {
						found = append(found, "binding")
					}
				case ir.ClosureSelf:
					found = append(found, "self")
				case ir.MakeClosure:
					if carrier.Function != generator {
						test.Errorf("%s: a carrier made for function %d, want parts", owner, carrier.Function)
					}
					found = append(found, "made")
				}
				return true
			})
			if len(found) != 1 {
				test.Errorf("%s: carriers %v in one call, want one", owner, found)
			}
			carriers[owner] = append(carriers[owner], found...)
			return true
		}
	}
	for _, function := range program.Functions {
		walk(function.Body, record(function.Name))
	}
	arrow := ""
	for owner := range carriers {
		if owner != "host" && owner != "sibling" {
			arrow = owner
		}
	}
	if strings.Join(carriers["host"], ",") != "binding,binding" ||
		strings.Join(carriers["sibling"], ",") != "self" ||
		strings.Join(carriers[arrow], ",") != "made" ||
		len(carriers) != 3 {
		test.Errorf(
			"carriers %v, want the parent's binding twice (the Iterable argument above the declaration, and the dropped call), the sibling's self, and one made in the arrow",
			carriers,
		)
	}
	if checkGeneratorRoadsError := checkGeneratorRoads(program); checkGeneratorRoadsError != nil {
		test.Errorf("the lowered program's roads: %v", checkGeneratorRoadsError)
	}
	// A sibling's write to a captured local is the sibling's own, which the generator's next step
	// reads; and a plain nested function* infers a void TReturn, which a one-read Iterable<T>
	// parameter never reads, so the void rules let its call through as they do a module generator's
	// (generatorStepped reads loweredGenerator, which says nested ones too). Mutant: nestedGenerator
	// taken out of loweredGenerator; the void row reads Refused, and the sibling row stops at the
	// declaration.
	for name, source := range map[string]string{
		"a sibling writes a captured local":                      "function host(): void {\nlet count = 0;\nfunction bump(): void { count++; }\nfunction* counted(): Generator<number, void, undefined> { bump(); yield count; bump(); yield count; }\nfor (const value of counted()) console.log(String(value));\n}\nhost();\n",
		"a plain nested function* into an Iterable<T> parameter": "function consume(items: Iterable<number>): number { let total = 0; for (const item of items) { total += item; } return total; }\nfunction host(): void {\nfunction* numbers() { yield 1; yield 2; }\nconsole.log(String(consume(numbers())));\n}\nhost();\n",
	} {
		if _, lowerSourceError := lowerSource(test, source); lowerSourceError != nil {
			test.Errorf("%s: %v", name, lowerSourceError)
		}
	}
}

// What S3a doesn't lower about a nested generator stops as not yet built, in its own words (Lower's
// and Memory's terms on #qk8rztp S3a), and a bare call whose completion value would be read stops
// as a module generator's does. Each row's words are a part of its stop, so a row that stops for
// another reason goes red too. Mutants: the captured-write stop dropped, and the write rows lower;
// the collect stop dropped, and the four collect rows lower into a helper with no carrier, whose
// call can't be emitted; the suspending parent's stop dropped, and the async and generator rows
// stop on NormalizeAsync's and checkGeneratorBody's words instead.
// Ruling: Adamic.md#functions.nested-function-lowering.
func TestNestedGeneratorRoadsAreNotYet(test *testing.T) {
	test.Parallel()
	host := func(body string) string { return "function host(): void {\n" + body + "\n}\nhost();\n" }
	const numbers = "function* numbers(): Generator<number, undefined, undefined> { yield 1; yield 2; }\n"
	const counted = "let count = 0;\nfunction* counted(): Generator<number, undefined, undefined> { BODY yield count; }\nfor (const value of counted()) console.log(String(value));"
	write := func(statement string) string { return host(strings.ReplaceAll(counted, "BODY", statement)) }
	const written = "where 'count', a captured local, is written inside a nested generator"
	const collected = "declared inside a function and consumed by spread, Array.from, new Map or new Set"
	probes := []struct{ name, source, reason string }{
		{"spread", host(numbers + "console.log([...numbers()].join(','));"), collected},
		{"Array.from", host(numbers + "console.log(Array.from(numbers()).join(','));"), collected},
		{"new Set", host(numbers + "console.log(String(new Set(numbers()).size));"), collected},
		{"new Map", host(
			"function* pairs(): Generator<[string, number], undefined, undefined> { yield ['a', 1]; }\nconsole.log(String(new Map(pairs()).size));",
		), collected},
		{"an assignment to a captured local", write("count = 1;"), written},
		{"a compound assignment", write("count += 1;"), written},
		{"an increment", write("count++;"), written},
		{"a destructuring target", write("[count] = [2];"), written},
		{"a logical assignment", host(
			"let seen = false;\nfunction* flagged(): Generator<boolean, undefined, undefined> { seen ||= true; yield seen; }\nfor (const value of flagged()) console.log(String(value));",
		), "where 'seen', a captured local, is written inside a nested generator"},
		{
			"a write by an arrow made inside the generator",
			write("const bump = (): void => { count++; }; bump();"),
			written,
		},
		// A prefix update's value is a helper lowering makes, with no declaration of its own, so the
		// count reaches it by the MakeClosure a function inside makes it with. Mutant: that edge
		// dropped, and this row lowers.
		{"a prefix update's helper", host(
			"let n = 0;\nfunction* counted(): Generator<number, undefined, undefined> { yield ++n; }\nfor (const value of counted()) console.log(String(value));",
		), "where 'n', a captured local, is written inside a nested generator"},
		// An object literal's getter is a function of its own, declared within the generator, so the
		// count reaches it by containment (Compiler's rule). Mutant: containment reduced to the
		// generator's own body, and this row lowers.
		{"an object literal's getter in the body", host(
			"let n = 0;\nfunction* counted(): Generator<number, undefined, undefined> { const o = { get x(): number { n++; return n; } }; yield o.x; }\nfor (const value of counted()) console.log(String(value));",
		), "where 'n', a captured local, is written inside a nested generator"},
		// A named function declared in the body stops first as a nested declaration in a generator
		// (checkGeneratorBody's NestedFrame clause). Mutant: that clause dropped; the row then stops at
		// the write count instead, which reaches bump by containment, and reads that stop's words.
		{"a named function in the body writing a captured local", host(
			"let n = 0;\nfunction* counted(): Generator<number, undefined, undefined> { function bump(): void { n++; } bump(); yield n; }\nfor (const value of counted()) console.log(String(value));",
		), "declaring a nested function"},
		{"a class in the body whose method writes a captured local", host(
			"let n = 0;\nfunction* counted(): Generator<number, undefined, undefined> { class Counter { bump(): number { n++; return n; } } yield new Counter().bump(); }\nfor (const value of counted()) console.log(String(value));",
		), "a class inside a function"},
		{"a nested generic generator", host(
			"function* inner<U>(seed: U): Generator<U, undefined, undefined> { yield seed; }\nfor (const value of inner(1)) console.log(String(value));",
		), "declared generic inside a function"},
		{
			"inside a generic function",
			"function host<T>(seed: T): T {\nfunction* inner(): Generator<number, undefined, undefined> { yield 1; }\nfor (const value of inner()) console.log(String(value));\nreturn seed;\n}\nconsole.log(host('s'));\n",
			"declared inside a generic function or class",
		},
		{
			"inside an async function",
			"async function host(): Promise<void> {\nfunction* inner(): Generator<number, undefined, undefined> { yield 1; }\nfor (const value of inner()) console.log(String(value));\n}\nawait host();\n",
			"declared inside an async function or a generator",
		},
		{
			"inside a generator",
			"function* outer(): Generator<number, undefined, undefined> {\nfunction* inner(): Generator<number, undefined, undefined> { yield 1; }\nyield 2;\n}\nfor (const value of outer()) console.log(String(value));\n",
			"declared inside an async function or a generator",
		},
		{"in a block", host(
			"if (String(1).length > 0) {\nfunction* inner(): Generator<number, undefined, undefined> { yield 1; }\nfor (const value of inner()) console.log(String(value));\n}",
		), "declared inside a function or a block"},
		{
			"the function as a value",
			host(numbers + "const make = numbers;\nfor (const value of make()) console.log(String(value));"),
			"a generator function declared inside a function, used other than by a call to it by name (#qk8rztp)",
		},
		// A shorthand property reads the declaration's value as the name written alone does (object.go's
		// shorthand through nestedReferenceOf). Mutant: shorthand reading its local directly, and the
		// typeof row lowers, an object holding a generator function no consumer keeps to itself.
		{
			"a shorthand property, only typeof read",
			host(numbers + "const held = { numbers };\nconsole.log(typeof held.numbers);"),
			"a generator function declared inside a function, used other than by a call to it by name (#qk8rztp)",
		},
		{"a shorthand property, called through", host(
			numbers + "const held = { numbers };\nfor (const value of held.numbers()) console.log(String(value));",
		), "a generator function declared inside a function, used other than by a call to it by name (#qk8rztp)"},
		{
			"stored",
			host(numbers + "const held = numbers();\nconsole.log(String(held.next().value));"),
			"a generator stored in a local, used other than once by a consumer that steps it",
		},
		{"passed as an argument", "function take(source: object): number { return source === undefined ? 0 : 1; }\n" +
			host(numbers+"console.log(String(take(numbers())));"), "used other than by a for-of"},
		{
			"returned",
			"function outer(): Generator<number, undefined, undefined> {\n" +
				numbers +
				"return numbers();\n}\nfor (const value of outer()) console.log(String(value));\n",
			"used other than by a for-of",
		},
		{"consumed inside a nested generator", host(
			numbers +
				"function* again(): Generator<number, undefined, undefined> { for (const value of numbers()) { yield value; } }\nfor (const value of again()) console.log(String(value));",
		), "inside an async function or a generator"},
		{
			"destructured",
			host(numbers + "const [first] = numbers();\nconsole.log(String(first));"),
			"consumed by destructuring",
		},
		{"a closure over its own local", host(
			"function* inner(): Generator<number, undefined, undefined> { let own = 1; const bump = (): void => { own++; }; bump(); yield own; }\nfor (const value of inner()) console.log(String(value));",
		), "a closure captures"},
		{"declaring a nested function", host(
			"function* inner(): Generator<number, undefined, undefined> { function helper(): number { return 1; } yield helper(); }\nfor (const value of inner()) console.log(String(value));",
		), "declaring a nested function"},
	}
	for _, probe := range probes {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceError := lowerSource(test, probe.source)
			var gap *NotYet
			if !errors.As(lowerSourceError, &gap) || !strings.Contains(gap.What, probe.reason) {
				test.Fatalf("got %v, want a NotYet saying %q", lowerSourceError, probe.reason)
			}
		})
	}
	// A plain function* infers a void TReturn, which destructuring reads: adamic/no-void-read refuses
	// it before lowering, for a nested generator's call as for a module one's.
	_, lowerSourceError := lowerSource(
		test,
		host("function* plain() { yield 1; }\nconst [first] = plain();\nconsole.log(String(first));"),
	)
	var refused *Refused
	if !errors.As(lowerSourceError, &refused) || !strings.Contains(refused.Error(), "adamic/no-void-read") {
		test.Errorf(
			"destructuring a plain nested function*: got %v, want adamic/no-void-read's refusal",
			lowerSourceError,
		)
	}
}

// Compiler's guard on #qk8rztp S3a: a nested generator's frame points out at its parent's cells,
// through its carrier, and that edge closes no cycle only while nothing those cells reach can hold a
// generator. That is a fact of every lowered program, not a sentence, so this reads it off each
// generator and iterable view fixture: no captured or environment local holds a Generator, and no
// parameter a generator is handed into through IterableOf is captured or an environment cell.
// S2c-4, which makes generators values, has to meet it, or first extend cycle_finder.go's reachLinks
// with the edge from a generator to its carrier's cells (Adamic.md, the frame's rule 4).
// The controls are a captured Generator local, a captured view parameter and, since S3c-1, a
// captured view parameter of a nested callee, handed its generator by a CallClosure, each put into a
// lowered program by hand, each of which the guard must see. Mutant: the guard's CallClosure case
// dropped, and the nested callee's control goes unseen.
func TestNoCapturedOrEnvironmentLocalCanHoldAGenerator(test *testing.T) {
	test.Parallel()
	var paths []string
	for _, pattern := range []string{
		"../../tests/oracle/testdata/generators/*.a",
		"../../tests/oracle/testdata/iterable_views/*.a",
	} {
		matches, globError := filepath.Glob(pattern)
		if globError != nil {
			test.Fatal(globError)
		}
		paths = append(paths, matches...)
	}
	if len(paths) < 50 {
		test.Fatalf("found only %d programs: the globs no longer find the fixtures", len(paths))
	}
	var nested *ir.Program
	var callee *ir.Program
	for _, path := range paths {
		loaded, loadError := load.Load([]string{path})
		if loadError != nil {
			test.Fatalf("%s: Load: %v", path, loadError)
		}
		program, lowerError := Lower(context.Background(), loaded)
		if lowerError != nil {
			test.Fatalf("%s: %v", path, lowerError)
		}
		for _, offense := range capturedGenerators(program) {
			test.Errorf("%s: %s", path, offense)
		}
		switch filepath.Base(path) {
		case "nested_iterable.a":
			nested = program
		case "nested_callee_view.a":
			callee = program
		}
	}
	if nested == nil {
		test.Fatal("no nested_iterable.a among the fixtures")
	}
	held := nested.Locals
	nested.Locals = append(
		append([]ir.Local{}, held...),
		ir.Local{Name: "held", Type: ir.Generator, Function: 0, Captured: true, EnvironmentCell: true},
	)
	if len(capturedGenerators(nested)) == 0 {
		test.Error("the control's captured Generator local went unseen: the guard can't fail")
	}
	nested.Locals = append([]ir.Local{}, held...)
	parameters := 0
	for _, function := range nested.Functions {
		walk(function.Body, func(node any) bool {
			if call, isCall := node.(ir.Call); isCall {
				for position, argument := range call.Arguments {
					if _, isIterable := argument.(ir.IterableOf); !isIterable {
						continue
					}
					for _, target := range nested.CallTargets(call) {
						nested.Locals[nested.Functions[target].Parameters[position]].Captured = true
						parameters++
					}
				}
			}
			return true
		})
	}
	if parameters == 0 || len(capturedGenerators(nested)) == 0 {
		test.Errorf("the control's %d captured view parameters went unseen: the guard can't fail", parameters)
	}
	// The same control through a nested callee (#qk8rztp S3c-1): every parameter a CallClosure hands
	// a generator into, made captured by hand, which the guard must see.
	if callee == nil {
		test.Fatal("no nested_callee_view.a among the fixtures")
	}
	closureParameters := 0
	for _, function := range callee.Functions {
		walk(function.Body, func(node any) bool {
			if call, isCall := node.(ir.CallClosure); isCall {
				for position, argument := range call.Arguments {
					if _, isIterable := argument.(ir.IterableOf); !isIterable {
						continue
					}
					for _, target := range callee.ClosureTargets(call).Functions {
						callee.Locals[callee.Functions[target].Parameters[position]].Captured = true
						closureParameters++
					}
				}
			}
			return true
		})
	}
	if closureParameters == 0 || len(capturedGenerators(callee)) == 0 {
		test.Errorf(
			"the control's %d captured nested callee parameters went unseen: the guard can't fail",
			closureParameters,
		)
	}
}

// capturedGenerators is every local of program that a closure's cell or a frame's environment holds
// and that can hold a generator, said for the guard: one whose representation is a Generator, and a
// parameter a generator's call is handed into through IterableOf, the one door from a generator to a
// slot of another representation (checkGeneratorRoads), by a module function's ir.Call or, since
// S3c-1, a nested callee's ir.CallClosure, whose targets are read through ClosureTargets as every
// reader of a closure call's targets must (go/compiler/ir's call_targets_guard_test.go).
func capturedGenerators(program *ir.Program) []string {
	var offenses []string
	for _, declared := range program.Locals {
		if (declared.Captured || declared.EnvironmentCell) && declared.Type == ir.Generator {
			offenses = append(offenses, "the captured local "+declared.Name+" holds a Generator")
		}
	}
	visit := func(node any) bool {
		var arguments []ir.Expression
		var targets []int
		switch call := node.(type) {
		case ir.Call:
			arguments, targets = call.Arguments, program.CallTargets(call)
		case ir.CallClosure:
			arguments, targets = call.Arguments, program.ClosureTargets(call).Functions
		}
		for position, argument := range arguments {
			if _, isIterable := argument.(ir.IterableOf); !isIterable {
				continue
			}
			for _, target := range targets {
				parameter := program.Locals[program.Functions[target].Parameters[position]]
				if parameter.Captured || parameter.EnvironmentCell {
					offenses = append(offenses, "the captured parameter "+parameter.Name+" is handed a generator")
				}
			}
		}
		return true
	}
	walk(program.Main, visit)
	for _, function := range program.Functions {
		walk(function.Body, visit)
	}
	return offenses
}
