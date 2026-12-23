package oracle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/native"
)

// heldFieldCopy is a copy of held seen through Wide, which keeps held's shape: its v is a bare number.
const heldFieldCopy = heldFieldSeenWider + `const c = { ...(wide ?? { v: 'none' }) };
console.log('before');
`

// heldFieldGone is a copy whose v holds undefined alone, seen as a number that may be missing.
const heldFieldGone = `type Maybe = { readonly v: number | undefined };
const gone: { readonly v: undefined } = { v: undefined };
const maybes = new Map<string, Maybe>();
maybes.set('a', gone);
const c = { ...(maybes.get('a') ?? { v: 1 }) };
console.log('before');
`

// heldFieldWritePins are programs that write a field the object holds another way, one for each road a write takes.
// Node answers each; native let go of a number's bits as an address, or left bits where an address is followed. A
// road that reads the field before it writes stops at the read, in the read's words.
var heldFieldWritePins = []struct {
	name, source string
	read         bool
}{
	{name: "string", source: heldFieldCopy + `c.v = 'x';
console.log(String(c.v));
`},
	{name: "number", source: heldFieldCopy + `c.v = 7;
console.log(String(c.v));
`},
	{name: "keyed", source: heldFieldCopy + `c['v'] = 'x';
console.log(String(c.v));
`},
	{name: "destructuring", source: heldFieldCopy + `[c.v] = ['x'];
console.log(String(c.v));
`},
	{name: "loop", source: heldFieldCopy + `let n = 0;
while (n < 3) {
	c.v = n % 2 === 0 ? 's' + String(n) : n;
	n++;
}
console.log(String(c.v));
`},
	{name: "class instance", source: `class Point { readonly v: number = 4660; }
const all = new Map<string, Wide>();
all.set('p', new Point());
const c = { ...(all.get('p') ?? { v: 'none' }) };
console.log('before');
c.v = 'x';
console.log(String(c.v) + String(held.v));
`},
	{name: "undefined", source: heldFieldGone + `c.v = 5;
console.log(String(c.v));
`},
	{name: "nullish", source: heldFieldGone + `c.v ??= 5;
console.log(String(c.v));
`},
	{name: "compound", read: true, source: heldFieldCopy + `c.v += '!';
console.log(String(c.v));
`},
	{name: "and", read: true, source: heldFieldCopy + `c.v &&= 'x';
console.log(String(c.v));
`},
}

// heldFieldWriteControls are writes the question lets through: each must agree with Node.
var heldFieldWriteControls = []struct{ name, source string }{
	// A boolean | undefined is written into a copy that holds a boolean.
	{"optional boolean", heldFieldFlag + `const copy: { v?: boolean } = { ...one };
copy.v = false;
console.log(String(copy.v) + String(one.v));
`},
	{"optional boolean or", heldFieldFlag + `const copy: { v?: boolean } = { ...one };
copy.v = false;
copy.v ||= true;
console.log(String(copy.v) + String(one.v));
`},
	{"optional boolean of a class", `class Flag { v: boolean = true; }
const copy: { v?: boolean } = new Flag();
copy.v = false;
console.log(String(copy.v));
`},
	{"undefined into a boolean", heldFieldFlag + `const copy: { v: boolean | undefined } = { ...one };
copy.v = undefined;
console.log(String(copy.v) + String(one.v));
`},
	{"boxed", `const own: Wide = { v: 'text' };
const copy = { ...own };
copy.v = 'x';
console.log(String(copy.v));
copy.v = 3;
console.log(String(copy.v) + String(held.v));
`},
	{"bare", `const copy: { v: number } = { ...held };
copy.v = 9;
copy.v += 1;
copy.v++;
console.log(String(copy.v) + String(held.v));
`},
	{"maybe", `const base: { readonly v: number | undefined } = { v: undefined };
const copy = { ...base };
copy.v = 5;
console.log(String(copy.v) + String(held.v));
`},
	{"class", `class Box { v: string | number = 'a'; set(to: string | number): void { this.v = to; } }
const box = new Box();
box.set(2);
console.log(String(box.v) + String(held.v));
`},
}

// heldFieldFlag is an object that holds v as a boolean.
const heldFieldFlag = `const one: { readonly v: boolean } = { v: true };
`

// Native stops before it writes a field held another way, in the form Adamic ruled.
func TestAFieldHeldAnotherWayIsNotWritten(test *testing.T) {
	test.Parallel()
	for _, pin := range heldFieldWritePins {
		for _, extension := range []string{".ts", ".a"} {
			test.Run(pin.name+extension, func(test *testing.T) {
				test.Parallel()
				path := heldFieldPath(test, extension, pin.source)
				form, verb, guard := ir.FieldHeldWrittenStop, "writing", "adamic_field_held_written"
				if pin.read {
					form, verb, guard = ir.FieldHeldBareStop, "reading", "adamic_field_held_boxed"
				}
				heldFieldStops(test, path, form, verb, guard, "v", "before\n")
			})
		}
	}
}

// The question lets through every write it shouldn't stop.
func TestAFieldHeldAsWrittenIsWritten(test *testing.T) {
	test.Parallel()
	for _, control := range heldFieldWriteControls {
		for _, extension := range []string{".ts", ".a"} {
			test.Run(control.name+extension, func(test *testing.T) {
				test.Parallel()
				heldFieldAgrees(test, heldFieldPath(test, extension, control.source))
			})
		}
	}
}

// Where no shape holds a name two ways, a write of it asks nothing: the C is the same as with the question taken out.
func TestAFieldHeldOneWayIsWrittenAsBefore(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "main.ts")
	source := `type Held = { word: string; count: number; on: boolean };
const held: Held = { word: 'w', count: 1, on: true };
held.word = 'x';
held.count += 2;
held.on = false;
console.log(held.word + String(held.count) + String(held.on));
`
	if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatalf("Lower: %v", loweredError)
	}
	asked := native.C(program)
	if strings.Contains(asked, "adamic_field_held_written(") {
		test.Fatal("a name held one way is asked about")
	}
	if unasked := native.CWithOptions(program, native.EmitOptions{UnguardedFieldReads: true}); asked != unasked {
		test.Fatal("the C differs where no name is held two ways")
	}
}
