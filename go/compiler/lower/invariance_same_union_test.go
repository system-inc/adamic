package lower

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/load"
)

const sameUnionArms = `interface Start { flags: number; items: undefined; readonly mutation: undefined }
interface Label { flags: number; items: string[] | undefined; readonly mutation: undefined }
interface Mutation { flags: number; items: string[]; readonly mutation: boolean }
type Flow = Start | Label | Mutation;
`

func TestInvarianceSameUnionViewLowers(test *testing.T) {
	test.Parallel()
	const source = sameUnionArms + `function hold(flow: Flow): Flow | undefined { return flow; }
const view = hold({ flags: 1, items: undefined, mutation: undefined });
console.log(String(view?.flags));
`
	for _, extension := range []string{".a", ".ts"} {
		test.Run(extension[1:], func(test *testing.T) {
			test.Parallel()
			program := lowersAndAgreesWithNodeAs(test, source, extension)
			if code, stdout, stderr := brandedNative(test, program); code != 0 || stdout != "1\n" || stderr != "" {
				test.Fatalf("native exit %d, stdout %q, stderr %q; want stdout 1", code, stdout, stderr)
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
func TestInvarianceSameUnionViewDependsOnNarrowedArm(test *testing.T) {
	test.Parallel()
	const original = sameUnionArms +
		`function starts(): Flow { return { flags: 1, items: undefined, mutation: undefined }; }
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
	const refusal = ": Adamic 0.1 refuses " +
		what +
		": the narrowing is kept across the call, which nothing proves leaves it holding; " +
		narrowedArmBindingFix
	for _, row := range []struct{ name, source, ts, where string }{
		{
			"original",
			original,
			"a field read through a union whose members store .mutation in different representations (Label as value, Mutation as boolean): Label stores a nullable reference",
			":12:10",
		},
		{"assigned stale", assigned("starts()"), "STOP", ":13:16"},
		{"assigned honest", assigned("mutates()"), "AGREE", ":13:16"},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			if row.ts == "STOP" || row.ts == "AGREE" {
				classes, observed := narrowedArmLetClasses(test, row.source)
				for backend, class := range classes {
					if class != row.ts {
						test.Fatalf("want %s on every backend, got %s on %s; %s", row.ts, class, backend, observed)
					}
				}
			} else {
				_, lowerSourceAsError := lowerSourceAs(test, row.source, ".ts")
				var stop *NotYet
				if !errors.As(lowerSourceAsError, &stop) ||
					stop.What != row.ts ||
					!strings.HasSuffix(stop.Where, "main.ts:10:6") {
					test.Fatalf("got %v, want %q at main.ts:10:6", lowerSourceAsError, row.ts)
				}
			}
			_, lowerSourceAsError := lowerSourceAs(test, row.source, ".a")
			var refused *Refused
			if want := "main.a" +
				row.where +
				refusal; !errors.As(lowerSourceAsError, &refused) ||
				!strings.HasSuffix(lowerSourceAsError.Error(), want) {
				test.Fatalf("got %v, want a refusal ending %q", lowerSourceAsError, want)
			}
		})
	}
}

// TypeScript rejects removing undefined at a normal assignment before widened
// can judge it. Ask widened directly with types obtained from the checker.
func TestInvarianceSameUnionViewStillJudgesNullishRemoval(test *testing.T) {
	test.Parallel()
	for _, extension := range []string{".a", ".ts"} {
		for _, absent := range []string{"undefined", "null"} {
			test.Run(absent+extension, func(test *testing.T) {
				test.Parallel()
				lowering, types := sameUnionTypes(test, sameUnionArms+"type Source = Flow | "+absent+";\n", extension)
				if found := lowering.widened(
					types["Source"],
					types["Flow"],
					map[[2]*checker.Type]bool{},
				); found == nil {
					test.Fatalf("removing %s bypassed the arm-by-arm judgment", absent)
				}
			})
		}
	}
}

func TestInvarianceSameUnionViewStillJudgesDifferentIdentity(test *testing.T) {
	test.Parallel()
	const source = sameUnionArms + `type Other = Start | Label | Mutation;
function hold(flow: Flow): Other | undefined { return flow; }
`
	for _, extension := range []string{".a", ".ts"} {
		test.Run(extension[1:], func(test *testing.T) {
			test.Parallel()
			_, types := sameUnionTypes(test, source, extension)
			flow, other := types["Flow"], types["Other"]
			if flow == other {
				test.Fatal("checker interned the two named unions to one identity")
			}
			if !slices.Equal(flow.Types(), other.Types()) {
				test.Fatal("the two unions must hold the same arms")
			}
			_, lowerSourceAsError := lowerSourceAs(test, source, extension)
			var refusal *Refused
			if !errors.As(lowerSourceAsError, &refusal) || !strings.Contains(refusal.What, "which can write") {
				test.Fatalf("got %v, want the mutable view refusal", lowerSourceAsError)
			}
		})
	}
}

// A mutable container's element is a slot: widenedArguments asks it back to the source before it
// recurses into widened, so the skip never reaches it, and undefined written through ys can't land
// where xs reads a Flow (Lower's should on #hjkfhws).
func TestInvarianceSameUnionViewStillJudgesContainerElement(test *testing.T) {
	test.Parallel()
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
			test.Run(road+extension, func(test *testing.T) {
				test.Parallel()
				_, lowerSourceAsError := lowerSourceAs(test, source, extension)
				var refusal *Refused
				if !errors.As(lowerSourceAsError, &refusal) || !strings.Contains(refusal.What, "which can write") {
					test.Fatalf("%s: got %v, want the mutable element refusal", road, lowerSourceAsError)
				}
			})
		}
	}
}

func sameUnionTypes(test *testing.T, source, extension string) (*lowering, map[string]*checker.Type) {
	test.Helper()
	program, loadError := load.Load([]string{writeAgreementSource(test, "main"+extension, source)})
	if loadError != nil {
		test.Fatal(loadError)
	}
	file := program.Files()[0]
	checked, release := program.Checker(context.Background(), file)
	test.Cleanup(release)
	types := map[string]*checker.Type{}
	for _, statement := range file.Statements.Nodes {
		if statement.Kind == ast.KindTypeAliasDeclaration {
			types[statement.Name().Text()] = checked.GetTypeAtLocation(statement.Name())
		}
	}
	return &lowering{checker: checked, program: program}, types
}

const sameUnionReadonlyArms = `interface Start { flags: number; readonly items: undefined; readonly mutation: undefined }
interface Label { flags: number; items: string[] | undefined; readonly mutation: undefined }
interface Mutation { flags: number; items: string[]; readonly mutation: boolean }
type Flow = Start | Label | Mutation;
`

func TestInvarianceSameUnionViewAddsFalse(test *testing.T) {
	test.Parallel()
	const source = sameUnionReadonlyArms +
		`function take(value: false | Flow | undefined): number { return value ? value.flags : 0; }
function hold(cond: boolean, value: Flow | undefined): number { return take(cond && value); }
console.log(String(hold(true, { flags: 1, items: undefined, mutation: undefined })));
console.log(String(hold(false, { flags: 2, items: undefined, mutation: undefined })));
console.log(String(hold(true, undefined)));
`
	for _, extension := range []string{".a", ".ts"} {
		test.Run(extension[1:], func(test *testing.T) {
			test.Parallel()
			program := lowersAndAgreesWithNodeAs(test, source, extension)
			if code, stdout, stderr := brandedNative(
				test,
				program,
			); code != 0 || stdout != "1\n0\n0\n" || stderr != "" {
				test.Fatalf("native exit %d, stdout %q, stderr %q; want stdout %q", code, stdout, stderr, "1\n0\n0\n")
			}
		})
	}
}

func TestInvarianceSameUnionViewAddsArray(test *testing.T) {
	test.Parallel()
	const source = sameUnionReadonlyArms +
		`function take(value: Flow[] | Flow | undefined): number { return value === undefined ? 0 : 1; }
function hold(value: Flow): number { return take(value); }
console.log(String(hold({ flags: 1, items: undefined, mutation: undefined })));
`
	for _, extension := range []string{".a", ".ts"} {
		test.Run(extension[1:], func(test *testing.T) {
			test.Parallel()
			lowersAndAgreesWithNodeAs(test, source, extension)
		})
	}
}

func TestInvarianceSameUnionViewRefusesAdditions(test *testing.T) {
	test.Parallel()
	const take = `function take(value: TARGET): number { return value === undefined ? 0 : 1; }
function hold(value: SOURCE): number { return take(value); }
`
	const why = ", whose readonly field items becomes writable: a readonly field may hold something narrower than undefined, which a write of string[] | undefined would replace"
	for _, pin := range []struct {
		name, declarations, source, target, view, location string
	}{
		{
			"array_length",
			strings.Replace(sameUnionReadonlyArms, "flags: number;", "flags: number; length: number;", 1),
			"Flow",
			"Flow[] | Flow | undefined",
			"Flow[] | Flow | undefined",
			":6:50",
		},
		{
			"object",
			sameUnionReadonlyArms + "interface Other { name: string }\n",
			"Flow",
			"Other | Flow | undefined",
			"Other | Flow | undefined",
			":7:50",
		},
		{
			"record",
			sameUnionReadonlyArms + "type RecordArm = { [key: string]: number };\n",
			"Flow",
			"RecordArm | Flow | undefined",
			"RecordArm | Flow | undefined",
			":7:50",
		},
		{
			"same_typeof",
			sameUnionReadonlyArms + "type Source = Flow | 4;\n",
			"Source",
			"Source | 5",
			"5 | Source",
			":7:52",
		},
	} {
		for _, extension := range []string{".a", ".ts"} {
			test.Run(pin.name+"/"+extension[1:], func(test *testing.T) {
				test.Parallel()
				source := pin.declarations +
					strings.NewReplacer("TARGET", pin.target, "SOURCE", pin.source).Replace(take)
				want := "a value of type " + pin.source + " seen as " + pin.view + why
				where := "main" + extension + pin.location
				_, lowerSourceAsError := lowerSourceAs(test, source, extension)
				var refusal *Refused
				if !errors.As(lowerSourceAsError, &refusal) ||
					refusal.What != want ||
					!strings.HasSuffix(refusal.Where, where) {
					test.Fatalf("got %v, want %q at %s", lowerSourceAsError, want, where)
				}
			})
		}
	}
}

func TestInvarianceSameUnionViewRequiresArrayProof(test *testing.T) {
	test.Parallel()
	const source = sameUnionReadonlyArms + `interface ArrayLike { length: number; 0: number }
type Source = Flow | ArrayLike;
function take(value: Source | Flow[] | undefined): number { return value === undefined ? 0 : 1; }
function hold(value: Source): number { return take(value); }
type Added = Flow[];
`
	const want = "a value of type Source seen as Flow[] | Source | undefined, whose readonly field items becomes writable: a readonly field may hold something narrower than undefined, which a write of string[] | undefined would replace"
	for _, extension := range []string{".a", ".ts"} {
		test.Run(extension[1:], func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, source, extension)
			var refusal *Refused
			if !errors.As(lowerSourceAsError, &refusal) ||
				refusal.What != want ||
				!strings.HasSuffix(refusal.Where, "main"+extension+":8:52") {
				test.Fatalf("got %v, want %q on line 8", lowerSourceAsError, want)
			}
			// Condition 2 already refuses ArrayLike's length. Ask condition 3
			// independently so the pin detects a missing runtime proof.
			lowering, types := sameUnionTypes(test, source, extension)
			if lowering.unionAdditionDistinguishable(types["Added"], types["Source"].Types()) {
				test.Fatal("Array.isArray cannot separate the added array from the ArrayLike arm")
			}
		})
	}
}

func TestInvarianceSameUnionViewRefusesArrayStoredTag(test *testing.T) {
	test.Parallel()
	const source = sameUnionReadonlyArms + `interface Tagged extends ReadonlyArray<number> { tag: number }
interface TagArm { tag: number }
type Source = Flow | TagArm;
function take(value: Source | Flow[] | undefined): number { return value === undefined ? 0 : 1; }
function hold(value: Source): number { return take(value); }
type TaggedSourceArm = TagArm;
`
	const want = "a value of type Source seen as Flow[] | Source | undefined, whose readonly field items becomes writable: a readonly field may hold something narrower than undefined, which a write of string[] | undefined would replace"
	for _, extension := range []string{".a", ".ts"} {
		test.Run(extension[1:], func(test *testing.T) {
			test.Parallel()
			lowering, types := sameUnionTypes(test, source, extension)
			if lowering.arrayExcludedArm(types["TaggedSourceArm"]) {
				test.Fatal("TagArm unexpectedly excludes arrays")
			}
			_, lowerSourceAsError := lowerSourceAs(test, source, extension)
			var refusal *Refused
			if !errors.As(lowerSourceAsError, &refusal) ||
				refusal.What != want ||
				!strings.HasSuffix(refusal.Where, "main"+extension+":9:52") {
				test.Fatalf("got %v, want %q at main%s:9:52", lowerSourceAsError, want, extension)
			}
		})
	}
}

func TestInvarianceSameUnionViewAddedKeepsIdentity(test *testing.T) {
	test.Parallel()
	const source = sameUnionReadonlyArms + `type FlowA = Start | Label | Mutation;
type FlowB = Start | Label | Mutation;
function take(value: false | FlowB | undefined): number { return value ? value.flags : 0; }
function hold(value: FlowA): number { return take(value); }
`
	const prefix = "a value of type FlowA seen as "
	const suffix = ", whose readonly field items becomes writable: a readonly field may hold something narrower than undefined, which a write of string[] | undefined would replace"
	for _, extension := range []string{".a", ".ts"} {
		test.Run(extension[1:], func(test *testing.T) {
			test.Parallel()
			_, types := sameUnionTypes(test, source, extension)
			flowA, flowB := types["FlowA"], types["FlowB"]
			if flowA == flowB {
				test.Fatal("checker interned FlowA and FlowB to one identity")
			}
			if !slices.Equal(flowA.Types(), flowB.Types()) {
				test.Fatal("FlowA and FlowB must hold the same arms")
			}
			_, lowerSourceAsError := lowerSourceAs(test, source, extension)
			var refusal *Refused
			where := "main" + extension + ":8:51"
			if !errors.As(lowerSourceAsError, &refusal) ||
				!strings.HasPrefix(refusal.What, prefix) ||
				!strings.HasSuffix(refusal.What, suffix) ||
				!strings.HasSuffix(refusal.Where, where) {
				test.Fatalf("got %v, want %q…%q at %s", lowerSourceAsError, prefix, suffix, where)
			}
		})
	}
}
