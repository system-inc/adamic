package lower

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/load"
)

const sameUnionArms = `interface Start { flags: number; items: undefined; readonly mutation: undefined }
interface Label { flags: number; items: string[] | undefined; readonly mutation: undefined }
interface Mutation { flags: number; items: string[]; readonly mutation: boolean }
type Flow = Start | Label | Mutation;
`

func TestInvarianceSameUnionViewLowers(t *testing.T) {
	t.Parallel()
	const source = sameUnionArms + `function hold(flow: Flow): Flow | undefined { return flow; }
const view = hold({ flags: 1, items: undefined, mutation: undefined });
console.log(String(view?.flags));
`
	for _, extension := range []string{".a", ".ts"} {
		t.Run(extension[1:], func(t *testing.T) {
			t.Parallel()
			program := lowersAndAgreesWithNodeAs(t, source, extension)
			if code, stdout, stderr := brandedNative(t, program); code != 0 || stdout != "1\n" || stderr != "" {
				t.Fatalf("native exit %d, stdout %q, stderr %q; want stdout 1", code, stdout, stderr)
			}
		})
	}
}

// The same-union skip in widened leans on every read through one arm being a checked cast or a narrowing, and a
// narrowing a call may undo is the narrowed-arm floor's (rule 3350, #qjcwp8v): .a refuses the read, and .ts reads
// it through the arm's checked view. The original program checks flow.mutation === true on the declared union, a
// read 3350's stop at :12 used to hide, and now meets that older gap first in .ts, a field read through a union
// whose members store .mutation in different representations (#svtsk2x), while .a refuses the read at :12. Its
// assignment-narrowed form reaches the checked read: the stale Start stops loudly at flow.mutation on every
// backend where Node prints undefined, and the honest twin, whose call writes a Mutation, agrees with Node.
func TestInvarianceSameUnionViewDependsOnNarrowedArm(t *testing.T) {
	t.Parallel()
	const original = sameUnionArms + `function starts(): Flow { return { flags: 1, items: undefined, mutation: undefined }; }
function use(start: Flow): number {
	let flow: Flow = start;
	const replace = (): void => { flow = starts(); };
	const view: Flow | undefined = flow;
	if (flow.mutation === true) {
		replace();
		return flow.items.length;
	}
	return 0;
}
console.log(String(use({ flags: 2, items: ["a"], mutation: true })));
`
	assigned := func(write string) string {
		return sameUnionArms + `function starts(): Flow { return { flags: 1, items: undefined, mutation: undefined }; }
function mutates(): Mutation { return { flags: 2, items: ["a"], mutation: true }; }
function use(start: Flow): string {
	let flow: Flow = start;
	const replace = (): void => { flow = ` + write + `; };
	const view: Flow | undefined = flow;
	flow = mutates();
	replace();
	return String(flow.mutation);
}
console.log(use(starts()));
`
	}
	const what = "a read of flow narrowed to Mutation where a call may have rewritten it (flow is assigned inside a function)"
	const refusal = ": Adamic 0.1 refuses " + what + ": the narrowing is kept across the call, which nothing proves leaves it holding; " + narrowedArmBindingFix
	for _, row := range []struct{ name, source, ts, where string }{
		{"original", original, "a field read through a union whose members store .mutation in different representations (Label as value, Mutation as boolean)", ":12:10"},
		{"assigned stale", assigned("starts()"), "STOP", ":13:16"},
		{"assigned honest", assigned("mutates()"), "AGREE", ":13:16"},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			if row.ts == "STOP" || row.ts == "AGREE" {
				classes, observed := narrowedArmLetClasses(t, row.source)
				for backend, class := range classes {
					if class != row.ts {
						t.Fatalf("want %s on every backend, got %s on %s; %s", row.ts, class, backend, observed)
					}
				}
			} else {
				_, err := lowerSourceAs(t, row.source, ".ts")
				var stop *NotYet
				if !errors.As(err, &stop) || stop.What != row.ts || !strings.HasSuffix(stop.Where, "main.ts:10:6") {
					t.Fatalf("got %v, want %q at main.ts:10:6", err, row.ts)
				}
			}
			_, err := lowerSourceAs(t, row.source, ".a")
			var refused *Refused
			if want := "main.a" + row.where + refusal; !errors.As(err, &refused) || !strings.HasSuffix(err.Error(), want) {
				t.Fatalf("got %v, want a refusal ending %q", err, want)
			}
		})
	}
}

// TypeScript rejects removing undefined at a normal assignment before widened
// can judge it. Ask widened directly with types obtained from the checker.
func TestInvarianceSameUnionViewStillJudgesNullishRemoval(t *testing.T) {
	t.Parallel()
	for _, extension := range []string{".a", ".ts"} {
		for _, absent := range []string{"undefined", "null"} {
			t.Run(absent+extension, func(t *testing.T) {
				t.Parallel()
				l, types := sameUnionTypes(t, sameUnionArms+"type Source = Flow | "+absent+";\n", extension)
				if found := l.widened(types["Source"], types["Flow"], map[[2]*checker.Type]bool{}); found == nil {
					t.Fatalf("removing %s bypassed the arm-by-arm judgment", absent)
				}
			})
		}
	}
}

func TestInvarianceSameUnionViewStillJudgesDifferentIdentity(t *testing.T) {
	t.Parallel()
	const source = sameUnionArms + `type Other = Start | Label | Mutation;
function hold(flow: Flow): Other | undefined { return flow; }
`
	for _, extension := range []string{".a", ".ts"} {
		t.Run(extension[1:], func(t *testing.T) {
			t.Parallel()
			_, types := sameUnionTypes(t, source, extension)
			flow, other := types["Flow"], types["Other"]
			if flow == other {
				t.Fatal("checker interned the two named unions to one identity")
			}
			if !slices.Equal(flow.Types(), other.Types()) {
				t.Fatal("the two unions must hold the same arms")
			}
			_, err := lowerSourceAs(t, source, extension)
			var refusal *Refused
			if !errors.As(err, &refusal) || !strings.Contains(refusal.What, "which can write") {
				t.Fatalf("got %v, want the mutable view refusal", err)
			}
		})
	}
}

// A mutable container's element is a slot: widenedArguments asks it back to the source before it
// recurses into widened, so the skip never reaches it, and undefined written through ys can't land
// where xs reads a Flow (Lower's should on #hjkfhws).
func TestInvarianceSameUnionViewStillJudgesContainerElement(t *testing.T) {
	t.Parallel()
	// Two roads to the element, from Language's probes a02 and a05 at J-6ep2aad: the array itself seen
	// wider and pushed through, and an array reached through a view of the object that holds it, whose
	// readonly field still holds a mutable array.
	sources := map[string]string{
		"direct": sameUnionArms + `function hold(xs: Flow[]): number {
	const ys: (Flow | undefined)[] = xs;
	ys.push(undefined);
	return ys.length;
}
console.log(String(hold([])));
`,
		"nested": sameUnionArms + `interface Branch { readonly antecedents: Flow[] }
function hold(branch: Branch): number {
	const view: { readonly antecedents: (Flow | undefined)[] } = branch;
	view.antecedents.push(undefined);
	return branch.antecedents.length;
}
console.log(String(hold({ antecedents: [] })));
`,
	}
	for road, source := range sources {
		for _, extension := range []string{".a", ".ts"} {
			t.Run(road+extension, func(t *testing.T) {
				t.Parallel()
				_, err := lowerSourceAs(t, source, extension)
				var refusal *Refused
				if !errors.As(err, &refusal) || !strings.Contains(refusal.What, "which can write") {
					t.Fatalf("%s: got %v, want the mutable element refusal", road, err)
				}
			})
		}
	}
}

func sameUnionTypes(t *testing.T, source, extension string) (*lowering, map[string]*checker.Type) {
	t.Helper()
	program, err := load.Load([]string{writeAgreementSource(t, "main"+extension, source)})
	if err != nil {
		t.Fatal(err)
	}
	file := program.Files()[0]
	checked, release := program.Checker(context.Background(), file)
	t.Cleanup(release)
	types := map[string]*checker.Type{}
	for _, statement := range file.Statements.Nodes {
		if statement.Kind == ast.KindTypeAliasDeclaration {
			types[statement.Name().Text()] = checked.GetTypeAtLocation(statement.Name())
		}
	}
	return &lowering{checker: checked, program: program}, types
}
