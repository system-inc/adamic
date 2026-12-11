package lower

import (
	"context"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
)

// enumTagSwingTwoSites refines one declared union to one member at two sites, each with a call between the
// tag test and the read, so the walk can't prove either and the swing takes both. The member holds a callable
// field, which a checked view can't read: its view registers, and each read stops on its own. C holds the whole
// open enum as its kind, so the refinement has no literal tag to test in place of the views (narrowingTagOf).
const enumTagSwingTwoSites = `enum K { A = 1, B = 2 }
enum F { X = 1 }
interface A { readonly kind: K.A; readonly flag: F; readonly f: () => string }
interface B { readonly kind: K.B; readonly b: string }
interface C { readonly kind: K; readonly f: () => string }
type N = A | B | C;
interface M { n: N }
function touch(): void {}
function one(m: M): string { if (m.n.kind === K.A) { touch(); return m.n.f(); } return 'b'; }
function two(m: M): string { if (m.n.kind === K.A) { touch(); return m.n.f(); } return 'b'; }
const a: A = { kind: K.A, flag: F.X, f: () => 'a' };
console.log(one({ n: a }));
console.log(two({ n: a }));
`

// A first-link lowering goes on past a stop, and each site the swing takes stops in its own unit, on its own
// line. It holds placement only: a callable field's view registers and its stop is at the read, so it never
// reaches a view that fails at registration, and the mutant that keeps such a failure's error for the pair
// survives here (J-51b5pqs). A view failing at registration is #3bf1yxs's to pin (Compiler's should on
// #x2cjvy9): narrowedCheckedViews keeps only views that registered, so such a pair is asked again at each site.
func TestEnumTagSwingSitesStopInTheirOwnUnits(test *testing.T) {
	test.Parallel()
	loaded, loadError := load.Load([]string{writeAgreementSource(test, "main.ts", enumTagSwingTwoSites)})
	if loadError != nil {
		test.Fatalf("Load: %v", loadError)
	}
	program, lowerWithOptionsError := LowerWithOptions(context.Background(), loaded, Options{FirstLinkTraps: true})
	if lowerWithOptionsError != nil {
		test.Fatalf("want a first-link lowering, got %v", lowerWithOptionsError)
	}
	var one bool
	var two bool
	for _, trap := range program.Traps {
		switch {
		case strings.HasSuffix(trap.Unit, " one") && strings.Contains(trap.Site, "main.ts:9:"):
			one = true
		case strings.HasSuffix(trap.Unit, " two") && strings.Contains(trap.Site, "main.ts:10:"):
			two = true
		}
	}
	if !one || !two {
		test.Fatalf("want a stop in one at line 9 and one in two at line 10, got %+v", program.Traps)
	}
}
