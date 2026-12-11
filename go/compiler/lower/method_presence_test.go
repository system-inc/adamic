package lower

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// presenceCounter is a class with a method, for the presence probes below; its read is on line 9.
const presenceCounter = "class Counter {\n\tcount = 0;\n\tstep(): number {\n\t\tthis.count += 1;\n\t\treturn this.count;\n\t}\n}\nconst counter = new Counter();\n"

// A method read only to test for it lowers at each consumer that only tests it (#4q1b2er,
// lowering_method_presence.go): typeof, !, a condition and the left of &&, through parentheses and through ?..
// The oracle holds what these run to (testdata/method_presence in go/tests/oracle); this holds that
// they lower at all.
func TestMethodPresenceTestsLower(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source string }{
		{"typeof a library global's method", "console.log(String(typeof Object.setPrototypeOf === 'function'));\n"},
		{
			"an array's method as a condition",
			"function fill<T>(array: T[], value: T): T[] {\n\tif (array.fill) {\n\t\tarray.fill(value);\n\t}\n\treturn array;\n}\nconsole.log(fill([1, 2], 3).join());\n",
		},
		{
			"a string's method as a condition",
			"function twice(text: string): string {\n\tif (text.repeat) {\n\t\treturn text.repeat(2);\n\t}\n\treturn text + text;\n}\nconsole.log(twice('ab'));\n",
		},
		{"typeof", presenceCounter + "console.log(typeof counter.step);\n"},
		{"!", presenceCounter + "console.log(String(!counter.step));\n"},
		{"the left of &&", presenceCounter + "console.log(String(counter.step && counter.step()));\n"},
		{"the test of ?:", presenceCounter + "console.log(String(counter.step ? counter.step() : 0));\n"},
		{"the test of while", presenceCounter + "while (counter.step) {\n\tcounter.step();\n\tbreak;\n}\n"},
		{"the test of for", presenceCounter + "for (; counter.step; ) {\n\tcounter.step();\n\tbreak;\n}\n"},
		{
			"the test of do...while",
			presenceCounter + "do {\n\tif (counter.step() > 2) {\n\t\tbreak;\n\t}\n} while (counter.step);\n",
		},
		{"in parentheses", presenceCounter + "console.log(typeof ((counter.step)));\n"},
		{"through ?.", presenceCounter +
			"function pick(): Counter | undefined {\n\treturn counter;\n}\nconsole.log(typeof pick()?.step);\nconsole.log(String(!pick()?.step));\n"},
		{
			"an interface condition",
			"interface Greeter {\n\tgreet(): string;\n}\nfunction probe(greeter: Greeter): string {\n\tif (greeter.greet) {\n\t\treturn greeter.greet();\n\t}\n\treturn 'none';\n}\nconsole.log(probe({ greet: () => 'hi' }));\n",
		},
		{
			"a structural method on the left of && in a condition",
			"interface Greeter {\n\tgreet(): void;\n}\nfunction probe(greeter: Greeter, flag: boolean): void {\n\tif (greeter.greet && flag) {\n\t\tgreeter.greet();\n\t}\n}\nprobe({ greet: () => console.log(\"hi\") }, true);\n",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			if _, lowerSourceError := lowerSource(test, probe.source); lowerSourceError != nil {
				test.Fatalf("want it to lower, got %v", lowerSourceError)
			}
		})
	}
}

// Every other consumer keeps the method value, and is refused with the same words a method read as a
// value always is, at the read: an alias (refused at the read, not where the alias is tested), ||, ??,
// an arm of ?:, an assignment, an argument, a return and a comma operand. So is an optional method's
// alias, though its presence test lowers (optional_member_presence_test.go). Mutant
// (testdata/method_presence/mutants.md in go/tests/oracle): presenceConsumer's check dropped admits
// every consumer, and these rows stop as not yet instead.
func TestMethodReadsThatKeepTheValueAreRefused(test *testing.T) {
	test.Parallel()
	const refusal = "Adamic 0.1 refuses a method read as a value (step would lose its object, and this with it)"
	for _, probe := range []struct{ name, source, want string }{
		{
			"an alias",
			presenceCounter + "const step = counter.step;\nconsole.log(typeof step);\n",
			"main.a:9:14: " + refusal,
		},
		{
			"||",
			presenceCounter + "const either = counter.step || ((): number => 0);\nconsole.log(String(either()));\n",
			"main.a:9:16: " + refusal,
		},
		{
			"??",
			presenceCounter + "const either = counter.step ?? ((): number => 0);\nconsole.log(String(either()));\n",
			"main.a:9:16: " + refusal,
		},
		{
			"an arm of ?:",
			presenceCounter +
				"const pick = counter.count > 0 ? counter.step : (): number => 0;\nconsole.log(String(pick()));\n",
			"main.a:9:34: " + refusal,
		},
		{
			"an assignment",
			presenceCounter + "let held = (): number => 0;\nheld = counter.step;\nconsole.log(String(held()));\n",
			"main.a:10:8: " + refusal,
		},
		{
			"an argument",
			presenceCounter +
				"function call(f: () => number): number {\n\treturn f();\n}\nconsole.log(String(call(counter.step)));\n",
			"main.a:12:25: " + refusal,
		},
		{
			"a return",
			presenceCounter + "function detach(): () => number {\n\treturn counter.step;\n}\n",
			"main.a:10:9: " + refusal,
		},
		{
			"a comma operand",
			presenceCounter + "console.log(typeof (counter.step(), counter.step));\n",
			"main.a:9:37: " + refusal,
		},
		{
			"an optional method's alias",
			"interface Maybe {\n\tm?(): number;\n}\nconst maybe: Maybe = { m() { return 1; } };\nconst held = maybe.m;\nconsole.log(typeof held);\n",
			"main.a:5:14: Adamic 0.1 refuses a method read as a value (m would lose its object, and this with it)",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceError := lowerSource(test, probe.source)
			var refused *Refused
			if !errors.As(lowerSourceError, &refused) || !strings.Contains(refused.Error(), probe.want) {
				test.Errorf("got %v, want a refusal containing %q", lowerSourceError, probe.want)
			}
		})
	}
}

// A presence test is a constant only where the receiver's construction proves the method there. A
// method signature on a program's interface reaches values Adamic didn't build as that type: an object
// literal handed to a parameter, a value let in by a checked cast whose real object may lack the
// method (Node says "undefined"), a host value; and a library method off anything but Adamic's own
// array or string, a Map's. Each is not yet, never folded to "function". Mutant
// (testdata/method_presence/mutants.md in go/tests/oracle): methodPresence's guard dropped folds these.
func TestMethodPresenceTheReceiverDoesntProveIsNotYet(test *testing.T) {
	test.Parallel()
	const unproven = "stage 0 can't lower " + methodPresenceUnproven + " yet"
	for _, probe := range []struct{ name, extension, source, want string }{
		{
			"an object literal handed to an interface parameter",
			".a",
			"interface Greeter {\n\tgreet(): string;\n}\nfunction probe(greeter: Greeter): string {\n\treturn typeof greeter.greet;\n}\nconsole.log(probe({ greet: () => 'hi' }));\n",
			"main.a:5:16: " + unproven,
		},
		// .a refuses this downcast outright; .ts keeps it a checked cast, whose view is the receiver.
		{
			"a cast receiver",
			".ts",
			"interface Circle {\n\treadonly kind: 'circle';\n\tarea(): number;\n}\nfunction probe(raw: { readonly kind: string }): string {\n\treturn typeof (raw as Circle).area;\n}\nconsole.log(probe({ kind: 'circle' }));\n",
			"main.ts:6:16: " + unproven,
		},
		{
			"a host value's method",
			".a",
			"import * as fs from 'node:fs';\nconst stats = fs.statSync('.');\nconsole.log(typeof stats.isFile);\n",
			"main.a:3:20: " + unproven,
		},
		{
			"a library method on a Map",
			".a",
			"const counts = new Map<string, number>();\ncounts.set('a', 1);\nconsole.log(typeof counts.get);\n",
			"main.a:3:20: " + unproven,
		},
		{
			"a method name on Object.prototype",
			".a",
			"interface Named { readonly tag: string; toString(): string }\nfunction probe(named: Named): string {\n return !named.toString ? 'absent' : 'present';\n}\nconsole.log(probe({tag: 'x', toString: () => \"own\"}));\n",
			"main.a:3:10: " + unproven,
		},
		{
			"a structural method on the left of && whose value is used",
			".a",
			"interface Greeter {\n\tgreet(): string;\n}\nfunction probe(greeter: Greeter): void {\n\tconsole.log(String(greeter.greet && greeter.greet()));\n}\nprobe({ greet: () => \"hi\" });\n",
			"main.a:5:21: " + unproven,
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, probe.source, probe.extension)
			var notYet *NotYet
			if !errors.As(lowerSourceAsError, &notYet) || !strings.HasSuffix(lowerSourceAsError.Error(), probe.want) {
				test.Errorf("got %v, want a not-yet ending %q", lowerSourceAsError, probe.want)
			}
		})
	}
}

// The call checks its own read after the condition, at the call's member location.
func TestMethodPresenceCallChecksItsOwnRead(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct {
		name, source, message string
		absent                bool
	}{
		{
			"required",
			"interface Greeter {\n\tgreet(): void;\n}\nfunction probe(greeter: Greeter): void {\n\tif (greeter.greet) {\n\t\tgreeter.greet();\n\t}\n}\nprobe({ greet: () => console.log(\"hi\") });\n",
			"main.a:6:3: method greet is absent",
			false,
		},
		{
			"optional",
			"interface Greeter {\n\tgreet?(): void;\n}\nfunction probe(greeter: Greeter): void {\n\tif (greeter.greet) {\n\t\tgreeter.greet();\n\t}\n}\nprobe({ greet: () => console.log(\"hi\") });\n",
			"undefined where the checker narrowed it away: a call since the narrowing put it back",
			true,
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			program, lowerSourceError := lowerSource(test, probe.source)
			if lowerSourceError != nil {
				test.Fatal(lowerSourceError)
			}
			calls := 0
			for _, function := range program.Functions {
				walk(function.Body, func(node any) bool {
					call, ok := node.(ir.CallClosure)
					if !ok {
						return true
					}
					calls++
					defined, ok := call.Closure.(ir.Defined)
					if !ok {
						test.Fatalf("call closure is %T, want ir.Defined", call.Closure)
					}
					property, ok := defined.Value.(ir.Property)
					if !ok || !property.Method || property.Name != "greet" || property.Absent != probe.absent {
						test.Fatalf(
							"checked read is %#v, want greet's method callee (Absent=%t)",
							defined.Value,
							probe.absent,
						)
					}
					if defined.Message != probe.message {
						test.Errorf("callee check says %q, want %q", defined.Message, probe.message)
					}
					return true
				})
			}
			if calls != 1 {
				test.Fatalf("got %d closure calls in lowered functions, want 1", calls)
			}
		})
	}
}

// What the IR can't yet say through ?. is not yet, in its own words: the left of && whose missing
// receiver would be the whole value, and a receiver held as a string, whose truthiness isn't its
// presence ("" has repeat).
func TestMethodPresenceThroughOptionalChainGaps(test *testing.T) {
	test.Parallel()
	chain, readError := os.ReadFile("../../tests/oracle/testdata/method_presence/required/chain.ts")
	if readError != nil {
		test.Fatal(readError)
	}
	for _, probe := range []struct{ name, source, extension, want string }{
		{
			"the left of &&",
			presenceCounter +
				"function pick(): Counter | undefined {\n\treturn counter;\n}\nconsole.log(String(pick()?.step && 1));\n",
			".a",
			"main.a:12:20: stage 0 can't lower the left of && reading a method through ?., whose missing receiver would be the value yet",
		},
		{
			"a string receiver",
			"function pick(): string | undefined {\n\treturn '';\n}\nconsole.log(typeof pick()?.repeat);\n",
			".a",
			"main.a:4:20: stage 0 can't lower a presence test of a method read through ?. on a string yet",
		},
		// Node prints absent, present and 2. Adamic stops before the read at the end of the chain.
		{
			"a required method after an optional step",
			string(chain),
			".ts",
			"main.ts:22:8: stage 0 can't lower a presence test of a method at the end of an optional chain longer than one step yet",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, probe.source, probe.extension)
			var notYet *NotYet
			if !errors.As(lowerSourceAsError, &notYet) || !strings.HasSuffix(lowerSourceAsError.Error(), probe.want) {
				test.Errorf("got %v, want a not-yet ending %q", lowerSourceAsError, probe.want)
			}
		})
	}
}

// presenceShadowed is a program class whose instance a write below tries to strip of m; the write is
// on line 7 and the presence test after it.
const presenceShadowed = "class A {\n\tm(): number {\n\t\treturn 1;\n\t}\n}\nconst a = new A();\n"

// (b) and (c) fold a presence test to a constant because nothing can take a method off Adamic's own
// array, string or class instance, and (a) because nothing can take one off a library global. These
// stops, other rules' refusals and not yets, are what say so: every road that could shadow or remove
// the method stops at the write, before the presence test is reached (Lower's and Language's reads on
// #4q1b2er). Whoever lifts one of them, Object.assign's not yet for an instance or an array target
// above all, must keep this fold sound: either the method stays there, or the fold asks. No mutant
// here, since each row holds another rule's stop. The ?: form (a.m ? 'yes' : 'no') never reaches
// Adamic: tsc refuses it first (TS2774, a function tested and not called), so the rows test typeof.
func TestMethodPresenceRestsOnTheseStops(test *testing.T) {
	test.Parallel()
	const tested = "console.log(typeof a.m === 'function' ? 'yes' : 'no');\n"
	const global = "console.log(typeof Object.setPrototypeOf);\n"
	for _, probe := range []struct{ name, source, at, want string }{
		{
			"Object.defineProperty on an instance",
			presenceShadowed + "Object.defineProperty(a, 'm', { value: undefined });\n" + tested,
			"7:1",
			"Adamic 0.1 refuses Object.defineProperty; property descriptors can change the presence, type or access behavior of fields",
		},
		{
			"Object.setPrototypeOf to null",
			presenceShadowed + "Object.setPrototypeOf(a, null);\n" + tested,
			"7:1",
			"Adamic 0.1 refuses Object.setPrototypeOf; prototypes expose or replace fields outside the declared shape",
		},
		{
			"Object.setPrototypeOf to another class's prototype",
			presenceShadowed +
				"class B {\n\tn(): number {\n\t\treturn 2;\n\t}\n}\nObject.setPrototypeOf(a, B.prototype);\n" +
				tested,
			"12:1",
			"Adamic 0.1 refuses Object.setPrototypeOf; prototypes expose or replace fields outside the declared shape",
		},
		{
			"Object.assign on an instance",
			presenceShadowed + "Object.assign(a, { m: undefined });\n" + tested,
			"7:15",
			"stage 0 can't lower Object.assign on a shape not proven by a plain literal or its const binding yet",
		},
		{
			"Object.assign on an array",
			"const xs = [1, 2];\nObject.assign(xs, { fill: undefined });\nconsole.log(typeof xs.fill === 'function' ? 'yes' : 'no');\n",
			"2:15",
			"stage 0 can't lower Object.assign on a shape not proven by a plain literal or its const binding yet",
		},
		{
			"Reflect.set on an instance",
			presenceShadowed + "Reflect.set(a, 'm', undefined);\n" + tested,
			"7:1",
			"stage 0 can't lower a namespace member without a lowered binding yet",
		},
		{
			"a write to the method",
			presenceShadowed + "a.m = (): number => 2;\n" + tested,
			"7:1",
			"Adamic 0.1 refuses a method read as a value (m would lose its object, and this with it)",
		},
		{
			"a write to a library global's method",
			"Object.setPrototypeOf = undefined as any;\n" + global,
			"1:1",
			"Adamic 0.1 refuses a method read as a value (setPrototypeOf would lose its object, and this with it)",
		},
		{
			"delete of a library global's method",
			"delete (Object as any).setPrototypeOf;\n" + global,
			"1:1",
			"Adamic 0.1 refuses delete; fixed objects cannot lose fields",
		},
	} {
		for _, extension := range []string{".a", ".ts"} {
			test.Run(probe.name+extension, func(test *testing.T) {
				test.Parallel()
				_, lowerSourceAsError := lowerSourceAs(test, probe.source, extension)
				if lowerSourceAsError == nil ||
					!strings.Contains(lowerSourceAsError.Error(), "main"+extension+":"+probe.at+": "+probe.want) {
					test.Fatalf("got %v, want the stop at %s: %q", lowerSourceAsError, probe.at, probe.want)
				}
				// The presence test is the program's last line, so a stop on an earlier one comes first.
				stopped, _, _ := strings.Cut(probe.at, ":")
				line, atoiError := strconv.Atoi(stopped)
				if atoiError != nil {
					test.Fatalf("the stop's position %q starts with no line: %v", probe.at, atoiError)
				}
				if line >= strings.Count(probe.source, "\n") {
					test.Errorf(
						"stopped on line %d, not before the presence test on line %d",
						line,
						strings.Count(probe.source, "\n"),
					)
				}
			})
		}
	}
}

// (a) and (b) fold "function" for any method all of whose declarations are bundled-library ones, which
// holds only because load pins every program to lib.es2024.d.ts (load.go's compilerOptions): the bundled
// libraries go on to lib.es2025, lib.es2026 and lib.esnext, whose members Node 24 may lack
// (Math.sumPrecise, Uint8Array.fromBase64). So a member each later level first declares must stay
// unknown to the checker, and one es2024 declares must be known, or the rows prove nothing. Mutant
// (testdata/method_presence/mutants.md in go/tests/oracle): load.go's Lib made lib.es2026.d.ts.
func TestMethodPresenceLibraryStopsAtEs2024(test *testing.T) {
	test.Parallel()
	if _, loadError := load.Load([]string{
		writeAgreementSource(test, "main.a", "console.log(String(Map.groupBy([1, 2], (value) => value % 2).size));\n"),
	}); loadError != nil {
		test.Fatalf("es2024's Map.groupBy: %v", loadError)
	}
	for _, probe := range []struct{ library, member, source string }{
		{"lib.es2025.regexp", "escape", "console.log(typeof RegExp.escape);\n"},
		{"lib.es2026.math", "sumPrecise", "console.log(typeof Math.sumPrecise);\n"},
		{"lib.es2026.typedarrays", "fromBase64", "console.log(typeof Uint8Array.fromBase64);\n"},
		{"lib.esnext.temporal", "Temporal", "console.log(typeof Temporal);\n"},
	} {
		test.Run(probe.library, func(test *testing.T) {
			test.Parallel()
			if _, loadError := load.Load(
				[]string{writeAgreementSource(test, "main.a", probe.source)},
			); loadError == nil || !strings.Contains(loadError.Error(), "'"+probe.member+"'") {
				test.Errorf(
					"%s's %s: got %v, want the checker not to know it. Load's library has moved past lib.es2024.d.ts, so method_presence.go's library fold may say \"function\" where Node has none",
					probe.library,
					probe.member,
					loadError,
				)
			}
		})
	}
}
