package lower

import (
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/javascript"
)

// enumTagSwingViewTypes is row 258's shape (Adamic.md#enums.tag-layout-proof) for the swing's condition 2 (#x2cjvy9,
// Adamic's ruling of Nov 25): a direct tag test of a field, m.n.kind === K.A, over a union of members whose tags are an
// open numeric enum's, with a call between the test and the read that the walk can't see past. reset writes b,
// a B, where the read takes an A, so the refined value is a lie at the read; keep writes a, an A, so its twin is
// honest. Every cast that would build the lie directly is refused before the swing (J-3y6bcjn), so a call that
// rewrites the field is the road. A's flag holds the whole open enum F, as kindPredicateTypes' A does, so the
// walk raises a hazard and the swing's view is what reads: without it closedKinds closes N, the walk proves the
// refinement, and the swing never runs (J-zy5mseq read the lie wrong at the head and under the mutant alike, a
// road #8nj5pn4 holds). Each row checks its .a copy is refused with family 1's words, so a pin can't miss the
// swing's road again.
const enumTagSwingViewTypes = `enum K { A = 1, B = 2 }
enum F { X = 1 }
interface A { readonly kind: K.A; readonly flag: F; a: number }
interface B { readonly kind: K.B; readonly b: string }
type N = A | B;
interface M { n: N }
const a: A = { kind: K.A, flag: F.X, a: 1 };
const b: B = { kind: K.B, b: "x" };
function reset(m: M): void { m.n = b; }
function keep(m: M): void { m.n = a; }
function use(x: A): string { return String(x.a + 1); }
`

// The swing reads an unproven open-enum refinement through each narrowed member's checked view, so a lie stops
// loudly at its read, never reading B's storage through A's layout: read directly, handed to a function taking
// the member, stored in an array of the member and read back, and read through a wider structural view. Each
// honest twin agrees with Node on both backends, and each lie stops with a deliberate panic at exit 70 on sanitized
// native and the JavaScript backend, where Node prints what reading a missing field gives; a write through
// the refined type stops at the write. A's a is writable for that row alone. Each lie stops at its own read
// under the member's checked view, m.n.a, x.a, wide.a or <write>.a (J-svh9wt1). Mutant: enumRefusal returning
// nil where it registers the swing's views (lowering_enums.go's narrowedCheckedViews), under which every lie reads B's
// storage through A's layout natively and the test goes red (J-svh9wt1). Registering the views without narrows
// changes nothing here, and neither does dropping a narrows view from lowering_view_widened.go's unentered fallback:
// a narrowed field read takes that fallback either way, and the reads are checked at the member's own view
// before any widening (J-k2nxabz, J-ja4ynd3), so neither is a mutant this test can catch.
func TestEnumTagSwingLiesStopAtEveryRead(test *testing.T) {
	test.Parallel()
	for _, road := range []struct{ name, read string }{
		{"direct", "return String(m.n.a + 1);"},
		{"through a function", "return use(m.n);"},
		{
			"stored in an array",
			"const held: A[] = [m.n]; let out = ''; for (const x of held) { out += String(x.a + 1); } return out;",
		},
		{"through a wider view", "const wide: { readonly a: number } = m.n; return String(wide.a + 1);"},
		// Language's r03 on #x2cjvy9: the view checks the receiver's layout before it stores, so no A-layout
		// store lands in a B.
		{"written through the refined type", "m.n.a = 5; return String(m.n.a);"},
	} {
		for _, side := range []struct{ name, call, want string }{
			{"honest", "keep", "AGREE"},
			{"lie", "reset", "STOP"},
		} {
			test.Run(road.name+" "+side.name, func(test *testing.T) {
				test.Parallel()
				source := enumTagSwingViewTypes +
					"function show(m: M): string { if (m.n.kind === K.A) { " +
					side.call +
					"(m); " +
					road.read +
					" } return 'b'; }\nconsole.log(show({ n: a }));\n"
				if _, lowerSourceAsError := lowerSourceAs(
					test,
					source,
					".a",
				); lowerSourceAsError == nil || !strings.Contains(lowerSourceAsError.Error(), kindPredicateRefusal) {
					test.Fatalf(
						"want the .a copy refused with %q, so the swing's road is what lowers the .ts copy, got %v",
						kindPredicateRefusal,
						lowerSourceAsError,
					)
				}
				program, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
				if lowerSourceAsError != nil {
					test.Fatalf("want it lowered, got %v", lowerSourceAsError)
				}
				node := runAgreementNode(test, writeAgreementSource(test, "main.ts", source))
				nativeCode, nativeStdout, nativeStderr := brandedNative(test, program)
				generated := runAgreementNode(
					test,
					writeAgreementSource(test, "generated.mjs", javascript.JavaScript(program)),
				)
				nativeClass := enumTagSwingClass(nativeCode, nativeStdout, nativeStderr, node)
				javascriptClass := enumTagSwingClass(
					generated.code,
					string(generated.stdout),
					string(generated.stderr),
					node,
				)
				if nativeClass != side.want || javascriptClass != side.want {
					test.Fatalf(
						"want %s on both backends, got native %s (exit %d stdout %q stderr %q) and JavaScript %s (exit %d stdout %q stderr %q); Node exit %d stdout %q",
						side.want,
						nativeClass,
						nativeCode,
						nativeStdout,
						nativeStderr,
						javascriptClass,
						generated.code,
						generated.stdout,
						generated.stderr,
						node.code,
						node.stdout,
					)
				}
			})
		}
	}
}
