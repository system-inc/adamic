package oracle

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// heldFieldPrelude is what each program begins with: held holds v as a bare number, through its own narrower type.
const heldFieldPrelude = `type Wide = { readonly v: string | number };
const held: { readonly v: number } = { v: 4660 };
`

// heldFieldSeenWider is held, seen through Wide by way of a map's set.
const heldFieldSeenWider = `const wides = new Map<string, Wide>();
wides.set('a', held);
const wide = wides.get('a');
`

// heldFieldBehindGetter gives a program a getter of v, so its reads of v go through dispatchers, one for each site
// and all under one symbol, which have to stay one body.
const heldFieldBehindGetter = `class Shown { get v(): string | number { return 'shown'; } }
function first(one: Wide): string { return String(one['v']); }
function second(one: Wide): string { return String(one['v']); }
`

// heldFieldPins are programs that read a bare number through a wider type, one for each road a read takes. Node
// answers each; native read the number's bits as an address. Each prints a line first, so the stop is seen to
// come after everything Node printed up to there.
var heldFieldPins = []struct {
	name, source, key, stdout string
}{
	{"map", heldFieldSeenWider + `console.log('before');
console.log(String(wide?.v));
`, "v", "before\n"},
	{"keyed", heldFieldSeenWider + `console.log('before');
if (wide !== undefined) {
	console.log(String(wide['v']));
}
`, "v", "before\n"},
	{"typeof", heldFieldSeenWider + `console.log('before');
if (wide !== undefined) {
	console.log(typeof wide.v);
}
`, "v", "before\n"},
	// A pattern at the top of a file, whose names the module's initializer holds by address.
	{"module pattern", heldFieldSeenWider + `const got = wide ?? { v: 'none' };
console.log('before');
const { v } = got;
console.log(String(v));
`, "v", "before\n"},
	{"destructured", heldFieldSeenWider + `console.log('before');
if (wide !== undefined) {
	const { v } = wide;
	console.log(String(v));
}
`, "v", "before\n"},
	{"shorthand", `const one = held;
const outer: { readonly one: Wide } = { one };
console.log('before');
console.log(String(outer.one.v));
`, "v", "before\n"},
	{"parameter", `function read(one: { readonly v: number }): string;
function read(one: { readonly v: string }): string;
function read(one: Wide): string { return String(one.v); }
console.log('before');
console.log(read(held));
`, "v", "before\n"},
	{"override", `class Base { make(): Wide { return { v: 'a' }; } show(): string { return String(this.make().v); } }
class Sub extends Base { override make(): { readonly v: number } { return held; } }
console.log('before');
console.log(new Sub().show());
`, "v", "before\n"},
	{"pattern", `const pair: readonly [number, string] = [4660, 'a'];
function show(pairs: readonly (readonly [number, string])[]): void;
function show(pairs: readonly (readonly [string, string])[]): void;
function show(pairs: readonly (readonly [string | number, string])[]): void {
	for (const [first, second] of pairs) {
		console.log(String(first) + ' ' + second);
	}
}
console.log('before');
show([pair]);
`, "0", "before\n"},
}

// heldFieldControls are programs where the guard stands and lets the read through: a name one shape holds bare and
// this object holds boxed, and reads of narrower types. Each must agree with Node.
var heldFieldControls = []struct{ name, source string }{
	{"boxed", `const own: Wide = { v: 12 };
const text: Wide = { v: 'text' };
console.log(String(own.v) + String(text.v) + String(held.v) + typeof own.v);
`},
	{"narrow", `function show(one: { readonly v: number | undefined }): string { return String(one.v); }
console.log([held].map(show).join());
`},
	// Lower refuses a bare field seen through a type that writes, so ||= and &&= only ever meet a boxed one.
	{"logical", `const made: { v: string | number } = { v: '' };
made.v ||= 'x';
made.v &&= 'y';
console.log(String(made.v) + String(held.v));
`},
	{"module pattern", `const got: Wide = { v: 'boxed' };
const { v } = got;
console.log(String(v) + String(held.v));
`},
	{"getter", heldFieldBehindGetter + `const both: Wide[] = [new Shown(), { v: 'plain' }];
for (const one of both) {
	console.log(first(one) + second(one) + String(held.v));
}
`},
	{"absent", `const none: { readonly v?: string | number } = {};
const some: { readonly v?: string | number } = { v: 'some' };
console.log(String(none.v) + String(some.v) + String(held.v));
`},
}

// heldFieldPath is the program in a file of its own, main and the extension, after the prelude.
func heldFieldPath(test *testing.T, extension, source string) string {
	test.Helper()
	path := filepath.Join(test.TempDir(), "main"+extension)
	if writeError := os.WriteFile(path, []byte(heldFieldPrelude+source), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return path
}

// heldFieldStops requires native to stop at path in form, saying verb and key, after stdout and everything Node
// printed up to there, JavaScript to answer as Node does, and the same program built without its guards
// (EmitOptions.UnguardedFieldReads) not to stop that way.
func heldFieldStops(test *testing.T, path, form, verb, guard, key, stdout string) {
	test.Helper()
	truth := onNode(test, path)
	if truth.exitCode != 0 || !strings.HasPrefix(string(truth.stdout), stdout) {
		test.Fatalf("source Node: %s", optionsBaseShown(truth))
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatalf("Lower: %v", loweredError)
	}
	if difference := disagreement(truth, onJavaScriptBackend(test, program)); difference != "" {
		test.Errorf("javascript: %s", difference)
	}
	stop := regexp.MustCompile("^adamic: panic: main\\.(ts|a):[1-9][0-9]*:[1-9][0-9]*: " +
		regexp.QuoteMeta(form+" ("+verb+" '"+key+"')") + "\n$")
	got, _ := natively(test, program)
	if got.exitCode != 70 || string(got.stdout) != stdout || !stop.Match(got.stderr) {
		test.Fatalf("native: %s", optionsBaseShown(got))
	}
	directory := test.TempDir()
	options := native_runtime.Options{Sanitize: true}
	code := native.CWithOptions(program, native.EmitOptions{Options: options, UnguardedFieldReads: true})
	if strings.Contains(code, guard+"(") {
		test.Fatal("the mutant still holds the guard")
	}
	if buildError := native.Build(code, filepath.Join(directory, "unguarded"), options); buildError != nil {
		test.Fatal(buildError)
	}
	// The command is made in the call that runs it, so the build floor reads its program.
	output, runError := exec.CommandContext(
		test.Context(),
		filepath.Join(directory, "unguarded"),
	).CombinedOutput()
	var exited *exec.ExitError
	if runError != nil && !errors.As(runError, &exited) {
		test.Fatal(runError)
	}
	if strings.Contains(string(output), form) {
		test.Fatalf("without the guard it still stops the same way: %s", output)
	}
}

// heldFieldAgrees requires both backends to answer as Node does.
func heldFieldAgrees(test *testing.T, path string) {
	test.Helper()
	truth := onNode(test, path)
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatalf("Lower: %v", loweredError)
	}
	got, _ := natively(test, program)
	answers := map[string]run{"native": got, "javascript": onJavaScriptBackend(test, program)}
	for backend, answer := range answers {
		if difference := disagreement(truth, answer); difference != "" {
			test.Errorf("%s: %s: %s", backend, difference, optionsBaseShown(answer))
		}
	}
}

// Native stops where a field held bare is read through a wider type, in the form Adamic ruled.
func TestAFieldHeldBareIsNotFollowedAsAnAddress(test *testing.T) {
	test.Parallel()
	for _, pin := range heldFieldPins {
		test.Run(pin.name, func(test *testing.T) {
			test.Parallel()
			path := heldFieldPath(test, ".ts", pin.source)
			heldFieldStops(test, path, ir.FieldHeldBareStop, "reading", "adamic_field_held_boxed", pin.key, pin.stdout)
		})
	}
}

// The guard lets through every read it shouldn't stop.
func TestAFieldHeldBoxedIsRead(test *testing.T) {
	test.Parallel()
	for _, control := range heldFieldControls {
		test.Run(control.name, func(test *testing.T) {
			test.Parallel()
			heldFieldAgrees(test, heldFieldPath(test, ".ts", control.source))
		})
	}
}

// A dispatcher serves every site that reads through it, so its stop names none. Mutant: built without the guard,
// it doesn't stop that way.
func TestAFieldHeldBareIsStoppedBehindAGetter(test *testing.T) {
	test.Parallel()
	path := heldFieldPath(test, ".ts", heldFieldBehindGetter+`const wides = new Map<string, Wide>();
wides.set('a', new Shown());
wides.set('b', held);
const shown = wides.get('a');
const bare = wides.get('b');
if (shown !== undefined && bare !== undefined) {
	console.log(first(shown));
	console.log(second(bare));
}
`)
	truth := onNode(test, path)
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatalf("Lower: %v", loweredError)
	}
	if difference := disagreement(truth, onJavaScriptBackend(test, program)); difference != "" {
		test.Errorf("javascript: %s", difference)
	}
	got, _ := natively(test, program)
	stop := "adamic: panic: " + ir.FieldHeldBareStop + " (reading 'v')\n"
	if got.exitCode != 70 || string(got.stdout) != "shown\n" || string(got.stderr) != stop {
		test.Fatalf("native: %s", optionsBaseShown(got))
	}
	unguarded := native.CWithOptions(program, native.EmitOptions{UnguardedFieldReads: true})
	if strings.Contains(unguarded, "adamic_field_held_boxed(") {
		test.Fatal("the mutant still holds the guard")
	}
}

// Two reads alike in one body, at different places, each stop with their own. Mutant: marks numbered without the
// place give both reads the first one's line.
func TestAFieldHeldBareIsStoppedAtItsOwnRead(test *testing.T) {
	test.Parallel()
	const both = `function both(one: Wide, other: Wide): void {
console.log(String(one.v));
console.log(String(other.v));
}
const plain: Wide = { v: 'plain' };
` + heldFieldSeenWider
	first := strings.Count(heldFieldPrelude, "\n") + 2
	for _, pin := range []struct {
		name, call, stdout string
		line               int
	}{
		{"first", "if (wide !== undefined) {\n\tboth(wide, plain);\n}\n", "", first},
		{"second", "if (wide !== undefined) {\n\tboth(plain, wide);\n}\n", "plain\n", first + 1},
	} {
		test.Run(pin.name, func(test *testing.T) {
			test.Parallel()
			program, loweredError := lowered(test, heldFieldPath(test, ".ts", both+pin.call))
			if loweredError != nil {
				test.Fatalf("Lower: %v", loweredError)
			}
			stop := regexp.MustCompile("^adamic: panic: main\\.ts:" + strconv.Itoa(pin.line) + ":[1-9][0-9]*: " +
				regexp.QuoteMeta(ir.FieldHeldBareStop+" (reading 'v')") + "\n$")
			got, _ := natively(test, program)
			if got.exitCode != 70 || string(got.stdout) != pin.stdout || !stop.Match(got.stderr) {
				test.Fatalf("native: %s", optionsBaseShown(got))
			}
		})
	}
}

// Where no shape holds a name bare, a union read of it is written as its slot alone: the C is the same as with
// the guard taken out.
func TestAFieldNoShapeHoldsBareIsReadAsBefore(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "main.ts")
	source := `type Held = { readonly word: string | boolean; readonly other?: number };
const held: Held = { word: 'w' };
const list: readonly Held[] = [held, { word: 'x' }];
for (const each of list) {
	console.log(String(each.word) + typeof held.word);
}
`
	if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatalf("Lower: %v", loweredError)
	}
	guarded := native.C(program)
	if strings.Contains(guarded, "adamic_field_held_boxed(") {
		test.Fatal("a name no shape holds bare is guarded")
	}
	if unguarded := native.CWithOptions(program, native.EmitOptions{UnguardedFieldReads: true}); guarded != unguarded {
		test.Fatal("the C differs where nothing is shared")
	}
}
