package lower

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
)

// viewArraysGathered is a checked view whose array two functions each copy through slice, a road with no checked
// form yet (TestViewCopyRoadsStopAtTheirRead), so checkViewArrays stops each at its own read, first's on line 8 and
// second's on line 12, each a unit of its own. The walk meets each slice again, where the IR keeps no node, and
// its stop names the function it lies in.
const viewArraysGathered = `interface Node { readonly kind: number; }
interface Base { readonly tag: 1; }
interface SyntaxList extends Base { readonly _children: readonly Node[]; }
const raw = { tag: 1 as const, _children: [{ kind: 7 }] };
const base: Base = raw;
const view = base as SyntaxList;
function first(): number {
    const copy = view._children.slice();
    return copy.length;
}
function second(): number {
    const copy = view._children.slice();
    return copy.length;
}
console.log(String(first() + second()));
`

// viewArraysGatheredSlice is the words of checkViewArrays' stop at a slice of a viewed array.
const viewArraysGatheredSlice = "a checked view's array read through slice (not checked yet)"

// viewArraysGatheredLower lowers viewArraysGathered as one first-link lowering, never again with every element read
// checked, and counts checkViewArrays' runs while it does. It sets the count, so a caller isn't parallel.
func viewArraysGatheredLower(t *testing.T) (*ir.Program, int64) {
	t.Helper()
	loaded, err := load.Load([]string{writeAgreementSource(t, "main.ts", viewArraysGathered)})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	entry := loaded.Files()[0]
	check, release := loaded.Checker(context.Background(), entry)
	t.Cleanup(release)
	var runs atomic.Int64
	viewArraysRuns.Store(&runs)
	defer viewArraysRuns.Store(nil)
	built, err := lowerWithElementKey(&viewElementKey{}, loaded, check, entry, nil, false, false, ModuleFormatEcmaScript, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	return built.result, runs.Load()
}

// viewArraysGatheredPass is the entries of a program's TrapJudgmentsAbandoned and TrapRepeatsPassedOver that name
// findCycles, whose checkLazyViewReads runs checkViewArrays.
func viewArraysGatheredPass(program *ir.Program) ([]ir.TrapJudgmentAbandoned, []ir.TrapRepeatPassedOver) {
	var abandoned []ir.TrapJudgmentAbandoned
	for _, entry := range program.TrapJudgmentsAbandoned {
		if entry.Pass == "findCycles" {
			abandoned = append(abandoned, entry)
		}
	}
	var repeats []ir.TrapRepeatPassedOver
	for _, entry := range program.TrapRepeatsPassedOver {
		if entry.Pass == "findCycles" {
			repeats = append(repeats, entry)
		}
	}
	return abandoned, repeats
}

// A first-link lowering's checkViewArrays gathers every finding of one run (#wavembw wall 13): first's slice and
// second's, each recorded at its own read in one run, second's Suspect past the first, and the walk's second meeting
// of each slice, at its function, passed over in the unit its use trapped, so no Gap and findCycles' judgment isn't
// abandoned. Mutants (first-link-view-arrays-gathered.mutants.md): A, the gather off, and second's row is made alone
// in a run of its own, not Suspect; B, the walk's stop at the file alone again, a third row firstLinkPass can't place,
// a Gap that abandons the judgment.
//
// Not parallel: viewArraysRuns counts every run of checkViewArrays in the process while it's set, and no parallel
// test runs beside a sequential one.
func TestFirstLinkViewArraysGatherEveryFinding(t *testing.T) {
	program, _ := viewArraysGatheredLower(t)
	rows := cyclesGatherRows(program)
	want := []string{"main.ts first", "main.ts second"}
	if len(rows) != len(want) {
		t.Fatalf("rows: got %+v, want first's and second's", rows)
	}
	for index, row := range rows {
		if row.Unit != want[index] || row.Kind != "NotYet" || row.Reason != viewArraysGatheredSlice || row.Echo || row.Suspect != (index > 0) {
			t.Errorf("row %d: got %+v, want %s stopped as %q, no Echo, Suspect past the first", index, row, want[index], viewArraysGatheredSlice)
		}
	}
	if abandoned, _ := viewArraysGatheredPass(program); len(abandoned) != 0 {
		t.Errorf("TrapJudgmentsAbandoned: got %+v, want none for findCycles", abandoned)
	}
}

// The gathered run is checkViewArrays' first, and it runs once more, to meet what no trap took away, and meets
// nothing: first's and second's code is the stub, and their recorded uses lie in trapped units, which it passes
// over. So it runs exactly twice, where stopping at the first finding runs it three times, once for each trap and
// once more, and nothing is counted a repeat.
// Mutants (first-link-view-arrays-gathered.mutants.md): A, the gather off, three runs; B, the walk's stop at the file
// alone again, a Gap that ends the runs at one; C, the trapped units' uses judged again, both met as repeats.
//
// Not parallel: viewArraysRuns counts every run of checkViewArrays in the process while it's set, and no parallel
// test runs beside a sequential one.
func TestFirstLinkViewArraysRunOnceMore(t *testing.T) {
	program, runs := viewArraysGatheredLower(t)
	if runs != 2 {
		t.Fatalf("checkViewArrays ran %d times, want exactly 2: the gathered run and the run again", runs)
	}
	if _, repeats := viewArraysGatheredPass(program); len(repeats) != 0 {
		t.Errorf("TrapRepeatsPassedOver: got %+v, want none: both findings' code was trapped", repeats)
	}
}

// Outside a first link checkViewArrays stops at its first finding, a NotYet, never gathered findings, and it's the
// first a first link gathers: the same site and the same words.
func TestViewArraysStopAtTheFirstOutsideAFirstLink(t *testing.T) {
	t.Parallel()
	_, err := lowerSourceAs(t, viewArraysGathered, ".ts")
	var gathered *firstLinkFindings
	var notYet *NotYet
	if errors.As(err, &gathered) || !errors.As(err, &notYet) || notYet.What != viewArraysGatheredSlice {
		t.Fatalf("outside a first link: got %T %v, want the one NotYet %q", err, err, viewArraysGatheredSlice)
	}
	program, err := lowerFirstLinkTS(t, viewArraysGathered, true)
	if err != nil {
		t.Fatal(err)
	}
	rows := cyclesGatherRows(program)
	if where := firstLinkLocalSite.ReplaceAllString(notYet.Where, "$1"); len(rows) == 0 || rows[0].Site != where || rows[0].Reason != notYet.What {
		t.Fatalf("a first link's first row: got %+v, want the stop outside one, %q at %s", rows, notYet.What, where)
	}
}

// viewArraysWalkOnly is a checked view's array concat takes as its receiver, a road that records no use (only
// concat's arguments are recorded), so the walk alone meets it, in f, where the IR keeps no node.
const viewArraysWalkOnly = `interface Node { readonly kind: number; }
interface Base { readonly tag: 1; }
interface SyntaxList extends Base { readonly _children: readonly Node[]; }
const raw = { tag: 1 as const, _children: [{ kind: 7 }] };
const base: Base = raw;
const view = base as SyntaxList;
const empty: readonly Node[] = [];
function f(): number {
    const both = view._children.concat(empty);
    return both.length;
}
console.log(String(f()));
`

// A stop only the walk makes names the function whose body holds it (#wavembw wall 14): f's concat of a viewed
// array, which no use records, traps f, one row, and nothing is abandoned, where naming the file alone it was a Gap
// that abandoned findCycles' judgment, 19 of them on tsc (J-3shev2b).
// Mutant (first-link-view-arrays-gathered.mutants.md, B): the walk's stop at the file alone again, a Gap row, and
// findCycles' judgment abandoned.
func TestFirstLinkViewArraysWalkStopTrapsItsFunction(t *testing.T) {
	t.Parallel()
	program, err := lowerFirstLinkTS(t, viewArraysWalkOnly, true)
	if err != nil {
		t.Fatal(err)
	}
	rows := cyclesGatherRows(program)
	if len(rows) != 1 || rows[0].Unit != "main.ts f" || rows[0].Kind != "NotYet" || rows[0].Reason != "a checked view's array read through concat (not checked yet)" {
		t.Fatalf("rows: got %+v, want f's one NotYet, its concat", rows)
	}
	if abandoned, _ := viewArraysGatheredPass(program); len(abandoned) != 0 {
		t.Errorf("TrapJudgmentsAbandoned: got %+v, want none for findCycles", abandoned)
	}
}
