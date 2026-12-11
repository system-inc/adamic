package lower

import (
	"errors"
	"strings"
	"testing"
)

const narrowedArmString = `interface U { kind: number; v: number }
interface L { kind: number; v: string }
type N = U | L;
function makeU(): N { return { kind: 1, v: 7 }; }
function makeL(): L { return { kind: 2, v: "abc" }; }
let flow: N = makeL();
`

const narrowedArmTagged = `interface U { kind: 1; v: number }
interface L { kind: 2; v: string }
type N = U | L;
function makeU(): U { return { kind: 1, v: 7 }; }
function makeL(): L { return { kind: 2, v: "abc" }; }
`

const narrowedArmRead = "console.log(String(flow.v.length));\n"

// A let a function other than its own writes, read narrowed across a call that may run that write (rule 3350,
// #h9tz4xe). Where every member of the arm is stored as an object the floor takes it (#qjcwp8v): .a refuses it at
// the read, and .ts reads through a checked view of the declared type, so each stale read here stops on release
// native, sanitized native and the JavaScript backend (`STOP`), or the view's own not yet stands where it can't hold
// a mutable array field (map-as-array). A scalar arm, an enum member or a literal key, keeps 3350's not yet in both.
// Ruling: Adamic.md#narrowing.read-after-writing-call.
func TestNarrowedArmReadOfACallWrittenLetIsNotYet(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source, where, what, want string }{
		{
			"number-as-string",
			narrowedArmString + "function replace(): void { flow = makeU(); }\nreplace();\n" + narrowedArmRead,
			":9:20",
			"a read of flow narrowed to L where a call may have rewritten it (flow is assigned inside replace)",
			"STOP",
		},
		{
			"map-as-array",
			`interface U { kind: number; v: Map<string, number> }
interface L { kind: number; v: string[] }
type N = U | L;
function makeU(): N { return { kind: 1, v: new Map([["a", 1]]) }; }
function makeL(): L { return { kind: 2, v: ["x", "y"] }; }
let flow: N = makeL();
function replace(): void { flow = makeU(); }
replace();
` + narrowedArmRead,
			":9:20",
			"a read of flow narrowed to L where a call may have rewritten it (flow is assigned inside replace)",
			"ViewNotYet",
		},
		{
			"three-arms-to-one",
			narrowedArmTagged +
				"let flow: U | L | undefined = makeL();\nfunction replace(): void { flow = makeU(); }\nreplace();\n" +
				narrowedArmRead,
			":9:20",
			"a read of flow narrowed to L where a call may have rewritten it (flow is assigned inside replace)",
			"STOP",
		},
		{
			"loop-back-edge",
			narrowedArmTagged + `function run(start: N): number {
	let flow: N = start;
	const replace = (): void => { flow = makeU(); };
	if (flow.kind !== 2) return 0;
	let result = 0;
	for (let i = 0; i < 2; i++) {
		result = flow.v.length;
		replace();
	}
	return result;
}
console.log(String(run(makeL())));
`,
			":12:12",
			"a read of flow narrowed to L where a call may have rewritten it (flow is assigned inside a function)",
			"STOP",
		},
		{
			"call-after-assignment",
			narrowedArmTagged +
				"let flow: N;\nfunction replace(): void { flow = makeU(); }\nflow = makeL();\nreplace();\n" +
				narrowedArmRead,
			":10:20",
			"a read of flow narrowed to L where a call may have rewritten it (flow is assigned inside replace)",
			"STOP",
		},
		{
			"conditional-assignment-may-skip",
			narrowedArmTagged + `function run(c: boolean): number {
	let flow: N = makeL();
	const replace = (): void => { flow = makeU(); };
	replace();
	if (c) { flow = makeL(); }
	return flow.v.length;
}
console.log(String(run(false)));
`,
			":11:9",
			"a read of flow narrowed to L where a call may have rewritten it (flow is assigned inside a function)",
			"STOP",
		},
		{
			"enum-switch-literal",
			`enum E { A, B }
let value: E = E.A;
function replace(): void { value = E.B; }
replace();
switch (value) {
case E.A: console.log("a"); break;
default: console.log("b"); break;
}
`,
			":5:9",
			"a read of value narrowed to E.A where a call may have rewritten it (value is assigned inside replace)",
			"NotYet",
		},
		{
			"computed-field-literal",
			`const values: { 0: string; 1: string } = { 0: "a", 1: "b" };
let key: 0 | 1 = 0;
function replace(): void { key = 1; }
replace();
console.log(values[key]);
`,
			":5:20",
			"a read of key narrowed to 0 where a call may have rewritten it (key is assigned inside replace)",
			"NotYet",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			for _, extension := range []string{".a", ".ts"} {
				test.Run(extension[1:], func(test *testing.T) {
					test.Parallel()
					switch {
					case probe.want != "NotYet" && extension == ".a":
						_, lowerSourceAsError := lowerSourceAs(test, probe.source, extension)
						want := "main.a" +
							probe.where +
							": Adamic 0.1 refuses " +
							probe.what +
							": the narrowing is kept across the call, which nothing proves leaves it holding; " +
							narrowedArmBindingFix
						var refused *Refused
						if !errors.As(lowerSourceAsError, &refused) ||
							!strings.HasSuffix(lowerSourceAsError.Error(), want) {
							test.Fatalf("got %v, want a refusal ending %q", lowerSourceAsError, want)
						}
					case probe.want == "STOP":
						classes, observed := narrowedArmLetClasses(test, probe.source)
						for backend, class := range classes {
							if class != "STOP" {
								test.Fatalf(
									"want the checked read to stop on every backend, got %s on %s; %s",
									class,
									backend,
									observed,
								)
							}
						}
					default:
						what := probe.what
						if probe.want == "ViewNotYet" {
							what = "a checked view of mutable array field v"
						}
						_, lowerSourceAsError := lowerSourceAs(test, probe.source, extension)
						var notYet *NotYet
						if !errors.As(lowerSourceAsError, &notYet) ||
							!strings.HasSuffix(notYet.Where, "main"+extension+probe.where) ||
							notYet.What != what {
							test.Fatalf(
								"got %v, want main%s%s: stage 0 can't lower %s yet",
								lowerSourceAsError,
								extension,
								probe.where,
								what,
							)
						}
					}
				})
			}
		})
	}
}

// Ruling: Adamic.md#narrowing.read-after-writing-call.
func TestNarrowedArmReadOfAnUnwrittenLetLowers(test *testing.T) {
	test.Parallel()
	for _, extension := range []string{".a", ".ts"} {
		test.Run(extension[1:], func(test *testing.T) {
			test.Parallel()
			if _, lowerSourceAsError := lowerSourceAs(
				test,
				narrowedArmString+"makeU();\n"+narrowedArmRead,
				extension,
			); lowerSourceAsError != nil {
				test.Fatalf("want the narrowed read to lower, got %v", lowerSourceAsError)
			}
		})
	}
}

// Ruling: Adamic.md#narrowing.read-after-writing-call.
func TestNarrowedArmReadOfCallWrittenScalarAgrees(test *testing.T) {
	test.Parallel()
	lowersAndAgreesWithNode(test, `enum E { A, B }
let value: E = E.A;
function replace(): void { value = E.B; }
replace();
console.log(String(value));
`)
}

// Ruling: Adamic.md#narrowing.read-after-writing-call.
func TestNarrowedArmReadWithNoInterveningCallLowers(test *testing.T) {
	test.Parallel()
	const source = narrowedArmTagged + `function run(start: N): number {
	let flow: N = start;
	const replace = (): void => { flow = makeU(); };
	if (flow.kind !== 2) return 0;
	return flow.v.length;
}
console.log(String(run(makeL())));
`
	for _, extension := range []string{".a", ".ts"} {
		test.Run(extension[1:], func(test *testing.T) {
			test.Parallel()
			lowersAndAgreesWithNodeAs(test, source, extension)
		})
	}
}

// The former over-refusal lowers because makeL completes before it writes flow.
// The writer's call to makeU stays in the uncalled closure.
// Ruling: Adamic.md#narrowing.read-after-writing-call.
func TestNarrowedArmReadWithUncalledClosureLowers(test *testing.T) {
	test.Parallel()
	const source = narrowedArmString + "const replace = (): void => { flow = makeU(); };\n" + narrowedArmRead
	for _, extension := range []string{".a", ".ts"} {
		test.Run(extension[1:], func(test *testing.T) {
			test.Parallel()
			lowersAndAgreesWithNodeAs(test, source, extension)
		})
	}
}

func TestNarrowedArmScalarBooleanBranchAgrees(test *testing.T) {
	test.Parallel()
	program := lowersAndAgreesWithNode(test, `let seen: boolean = true;
function clear(): void { seen = false; }
clear();
if (!seen) console.log("no"); else console.log("yes");
`)
	if code, stdout, stderr := brandedNative(test, program); code != 0 || stdout != "no\n" || stderr != "" {
		test.Fatalf("native exit %d, stdout %q, stderr %q; want stdout no", code, stdout, stderr)
	}
}

// Ruling: Adamic.md#narrowing.read-after-writing-call.
func TestNarrowedArmReadThatOnlyStripsUndefinedAgrees(test *testing.T) {
	test.Parallel()
	const source = `class Box { n: number = 1; }
let x: Box | undefined = new Box();
function clear(): void { x = undefined; }
clear();
console.log(String(x.n));
`
	const typeError = "TypeError: Cannot read properties of undefined (reading 'n')"
	for _, extension := range []string{".a", ".ts"} {
		test.Run(extension[1:], func(test *testing.T) {
			test.Parallel()
			path := writeAgreementSource(test, "main"+extension, source)
			truth := runAgreementNode(test, path)
			if truth.code == 0 || len(truth.stdout) != 0 || !strings.Contains(string(truth.stderr), typeError) {
				test.Fatalf(
					"source Node: exit %d, stdout %q, stderr %q; want %s",
					truth.code,
					truth.stdout,
					truth.stderr,
					typeError,
				)
			}
			brandedStopsProgram(test, lowerAgreementEntry(test, path), "adamic: panic: "+typeError+"\n")
		})
	}
}

func TestNarrowedArmScalarPresenceQuestionAgrees(test *testing.T) {
	test.Parallel()
	program := lowersAndAgreesWithNode(test, `let flag: boolean | undefined = true;
function drop(): void { flag = undefined; }
drop();
console.log(String(flag === undefined));
`)
	if code, stdout, stderr := brandedNative(test, program); code != 0 || stdout != "true\n" || stderr != "" {
		test.Fatalf("native exit %d, stdout %q, stderr %q; want stdout true", code, stdout, stderr)
	}
}
