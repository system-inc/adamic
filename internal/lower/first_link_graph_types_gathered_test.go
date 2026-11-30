package lower

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
)

// graphGathered is a graph program for one of graphTypes' four judgments, whose stop first and second each make,
// in a unit of its own: file is main.ts or main.a, and words is the stop's, which each row's reason holds.
type graphGathered struct {
	name, file, words, source string
}

// graphGatheredPrograms is one graphGathered for each judgment graphTypes ends at its first stop outside a first
// link: viewPairGuard, judgeRecordSlots' record stop, graphFlows, and graphAdoptionBoundary's graphUnplanned.
var graphGatheredPrograms = []graphGathered{
	{"viewPairGuard", "main.ts", "which the cycle finder doesn't relate yet", graphReviewCycle +
		"interface XLeaf { readonly v: number } interface YLeaf { readonly w: string } interface X { readonly x: XLeaf } interface Y { readonly y: YLeaf } interface A { readonly a: number; readonly inner: X } interface C { readonly c: number } interface B { readonly b: number; readonly inner: Y } " +
		"function first(u: A | B | C): X { const inner = (u as A).inner; return inner; } " +
		"function second(u: A | B | C): X { const inner = (u as A).inner; return inner; } " +
		"console.log(String(first({ a: 1, inner: { x: { v: 4 } } }).x.v) + String(second({ a: 2, inner: { x: { v: 5 } } }).x.v) + String(link.next === link));\n"},
	// judgeRecordSlots notes one record slot for each holder type's first slot that can close a cycle, at that
	// slot's first unproven write (slotsOf), so first and second each write the slot of a holder type of their own:
	// Node's r and Item's r, an Item no Node relates to.
	{"judgeRecordSlots", "main.ts", "a record written into a graph slot", `interface Node { name: string; next: Node[]; r: Node[] | Record<string, number> }
interface Item { tag: number; next: Item[]; r: Item[] | Record<string, string> }
const a: Node = { name: 'a' + '', next: [], r: {} };
const b: Node = { name: 'b' + '', next: [a], r: {} };
a.next.push(b);
const c: Item = { tag: 1, next: [], r: {} };
const d: Item = { tag: 2, next: [c], r: {} };
c.next.push(d);
function first(n: Node): void {
    n.r = n.next.slice();
}
function second(n: Item): void {
    n.r = n.next.slice();
}
first(a);
second(c);
console.log(a.name + String(c.tag));
`},
	// One slot, Node's r, that first and second each write: in a gathered run slotsOf notes every unproven write
	// of a slot, each at its own site, where any other notes its first alone.
	{"judgeRecordSlotsOneSlot", "main.ts", "a record written into a graph slot", `interface Node { name: string; next: Node[]; r: Node[] | Record<string, number> }
const a: Node = { name: 'a' + '', next: [], r: {} };
const b: Node = { name: 'b' + '', next: [a], r: {} };
a.next.push(b);
function first(n: Node): void {
    n.r = n.next.slice();
}
function second(n: Node): void {
    n.r = n.next.slice();
}
first(a);
second(b);
console.log(a.name);
`},
	// Two slots of one holder, Node's r and s, which first and second each write one of: in a gathered run slotsOf
	// goes on past the holder's first slot that can close a cycle to the rest, where any other returns at it.
	{"judgeRecordSlotsTwoSlots", "main.ts", "a record written into a graph slot", `interface Node { name: string; next: Node[]; r: Node[] | Record<string, number>; s: Node[] | Record<string, string> }
const a: Node = { name: 'a' + '', next: [], r: {}, s: {} };
const b: Node = { name: 'b' + '', next: [a], r: {}, s: {} };
a.next.push(b);
function first(n: Node): void {
    n.r = n.next.slice();
}
function second(n: Node): void {
    n.s = n.next.slice();
}
first(a);
second(b);
console.log(a.name);
`},
	{"graphFlows", "main.ts", "a graph value a for-of pattern takes from an array literal, which the plan doesn't follow", `interface Cell { next: Cell | undefined }
const head: Cell = { next: undefined };
head.next = head;
function first(): void {
    for (const [n] of [[{ next: undefined }, 0] as [Cell, number]]) {
        head.next = n;
    }
}
function second(): void {
    for (const [m] of [[{ next: undefined }, 1] as [Cell, number]]) {
        head.next = m;
    }
}
first();
second();
console.log(head.next === head ? 'head' : 'fresh');
`},
	{"graphAdoptionBoundary", "main.a", "a record's entries in a graph program", `interface Node { name: string; next: Node[]; pairs: [string, Node][] }
function first(record: Record<string, Node>): [string, Node][] {
    return Object.entries(record);
}
function second(record: Record<string, Node>): [string, Node][] {
    return Object.entries(record);
}
const a: Node = { name: 'a' + '', next: [], pairs: [] };
const b: Node = { name: 'b' + '', next: [a], pairs: [] };
a.next.push(b);
const record: Record<string, Node> = { b: b };
a.pairs = first(record);
b.pairs = second(record);
console.log(` + "`${a.name} ${a.pairs.length} ${b.pairs.length}`" + `);
`},
}

// graphGatheredLower lowers program as one first-link lowering, never again with every element read checked, and
// counts findCycles' runs while it does. It sets the count, so a caller isn't parallel.
func graphGatheredLower(t *testing.T, program graphGathered) (*ir.Program, int64) {
	t.Helper()
	loaded, err := load.Load([]string{writeAgreementSource(t, program.file, program.source)})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	entry := loaded.Files()[0]
	check, release := loaded.Checker(context.Background(), entry)
	t.Cleanup(release)
	var runs atomic.Int64
	findCyclesRuns.Store(&runs)
	defer findCyclesRuns.Store(nil)
	built, err := lowerWithElementKey(&viewElementKey{}, loaded, check, entry, nil, false, false, ModuleFormatEcmaScript, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	return built.result, runs.Load()
}

// A first-link lowering's graphTypes gathers every stop of each of its four first-only judgments in one run
// (#wavembw wall 13, J-wq2v3gv, Compiler's ruling): first's and second's stops are both recorded, each trapping its
// own unit, every row past the first Suspect, and findCycles runs exactly twice, the gathered run and the run again,
// which meets nothing new. Mutants (first-link-graph-types-gathered.mutants.md, A to D): each judgment back to its
// first stop, and findCycles runs once more for each stop it then meets alone, three runs or more, where the count
// fails first.
//
// Not parallel: findCyclesRuns counts every run of findCycles in the process while it's set, and no parallel test
// runs beside a sequential one.
func TestFirstLinkGraphTypesGatherEachJudgment(t *testing.T) {
	for _, program := range graphGatheredPrograms {
		t.Run(program.name, func(t *testing.T) {
			lowered, runs := graphGatheredLower(t, program)
			rows := cyclesGatherRows(lowered)
			if runs != 2 {
				t.Fatalf("findCycles ran %d times, want exactly 2: the gathered run and the run again (rows %+v)", runs, rows)
			}
			found := map[string]bool{}
			for index, row := range rows {
				if row.Suspect != (index > 0) || row.Kind == "Gap" || row.Echo {
					t.Errorf("row %d: got %+v, want no Gap and no Echo, Suspect past the first", index, row)
				}
				if strings.Contains(row.Reason, program.words) {
					found[row.Unit] = true
				}
			}
			for _, unit := range []string{program.file + " first", program.file + " second"} {
				if !found[unit] {
					t.Errorf("no row of %s holding %q: rows %+v", unit, program.words, rows)
				}
			}
			for _, entry := range lowered.TrapJudgmentsAbandoned {
				if entry.Pass == "findCycles" {
					t.Errorf("TrapJudgmentsAbandoned: got %+v, want none for findCycles", lowered.TrapJudgmentsAbandoned)
					break
				}
			}
		})
	}
}

// Outside a first link each of the four judgments stops at its first finding, never gathered findings, and it's
// the stop a first link records first: the same site and the same words.
func TestGraphTypesJudgmentsStopAtTheFirstOutsideAFirstLink(t *testing.T) {
	t.Parallel()
	for _, program := range graphGatheredPrograms {
		t.Run(program.name, func(t *testing.T) {
			t.Parallel()
			_, err := lowerSourceAs(t, program.source, program.file[strings.LastIndexByte(program.file, '.'):])
			var gathered *firstLinkFindings
			var notYet *NotYet
			var refused *Refused
			what, where := "", ""
			switch {
			case errors.As(err, &gathered):
				t.Fatalf("outside a first link: got gathered findings %v, want one stop", err)
			case errors.As(err, &notYet):
				what, where = notYet.What, notYet.Where
			case errors.As(err, &refused):
				what, where = refused.What, refused.Where
			default:
				t.Fatalf("outside a first link: got %T %v, want one stop holding %q", err, err, program.words)
			}
			if !strings.Contains(what, program.words) {
				t.Fatalf("outside a first link: got %q, want a stop holding %q", what, program.words)
			}
			lower := lowerFirstLink
			if program.file == "main.ts" {
				lower = lowerFirstLinkTS
			}
			lowered, err := lower(t, program.source, true)
			if err != nil {
				t.Fatal(err)
			}
			// Both sides are read from main.ts: on, never with the test's temporary directory, which ordinary lowering's
			// words carry and cyclesGatherRows takes out (firstLinkLocalSites).
			rows := cyclesGatherRows(lowered)
			local, words := firstLinkLocalSite.ReplaceAllString(where, "$1"), firstLinkLocalSite.ReplaceAllString(what, "$1")
			if len(rows) == 0 || rows[0].Site != local || rows[0].Reason != words {
				t.Fatalf("a first link's first row: got %+v, want the stop outside one, %q at %s", rows, words, local)
			}
		})
	}
}
