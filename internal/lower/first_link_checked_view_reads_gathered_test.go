package lower

import (
	"errors"
	"strings"
	"testing"
)

// checkedViewReadsGathered is a program whose first and second each read a class instance field through a checked
// view, a finding of judgeCheckedViewReads in each, as TestViewDiagnosticClassInstanceField's plain.ts reads one.
var checkedViewReadsGathered = graphGathered{"judgeCheckedViewReads", "main.ts", "a class instance field thing of class Thing read through a checked view", `interface Root { readonly kind: 'Holder'; }
class Thing { readonly n = 5; }
interface Inner { readonly tag: 'I'; readonly thing: Thing; }
interface Viewed extends Root { readonly value: Inner; }
function first(base: Root): number {
    return (base as Viewed).value.thing.n;
}
function second(base: Root): number {
    return (base as Viewed).value.thing.n;
}
const raw = { kind: 'Holder' as const, value: { tag: 'I' as const, thing: new Thing() } };
const base: Root = raw;
console.log(String(first(base) + second(base)));
`}

// A first-link run of findCycles has judgeCheckedViewReads gather every finding (#wavembw wall 15, J-p01sdpn,
// Compiler's ruling): first's and second's reads are both recorded, each trapping its own unit, second's Suspect,
// no Gap, no Echo, nothing of findCycles abandoned, and findCycles runs exactly twice, the gathered run and the run
// again, which meets nothing new. Mutant (first-link-checked-view-reads-gathered.mutants.md, A): the judgment back
// to its first finding, and findCycles runs three times where it wants two.
//
// Not parallel: findCyclesRuns counts every run of findCycles in the process while it's set, and no parallel test
// runs beside a sequential one.
func TestFirstLinkCheckedViewReadsGatherEveryFinding(t *testing.T) {
	lowered, runs := graphGatheredLower(t, checkedViewReadsGathered)
	rows := cyclesGatherRows(lowered)
	if runs != 2 {
		t.Fatalf("findCycles ran %d times, want exactly 2: the gathered run and the run again (rows %+v)", runs, rows)
	}
	found := map[string]bool{}
	for index, row := range rows {
		if row.Suspect != (index > 0) || row.Kind == "Gap" || row.Echo {
			t.Errorf("row %d: got %+v, want no Gap and no Echo, Suspect past the first", index, row)
		}
		if strings.Contains(row.Reason, checkedViewReadsGathered.words) {
			found[row.Unit] = true
		}
	}
	for _, unit := range []string{"main.ts first", "main.ts second"} {
		if !found[unit] {
			t.Errorf("no row of %s holding %q: rows %+v", unit, checkedViewReadsGathered.words, rows)
		}
	}
	for _, entry := range lowered.TrapJudgmentsAbandoned {
		if entry.Pass == "findCycles" {
			t.Errorf("TrapJudgmentsAbandoned: got %+v, want none for findCycles", lowered.TrapJudgmentsAbandoned)
			break
		}
	}
}

// Outside a first link the same program stops at judgeCheckedViewReads' first finding, never gathered findings, and
// it's the stop a first link records first: the same site and the same words.
func TestCheckedViewReadsStopAtTheFirstOutsideAFirstLink(t *testing.T) {
	t.Parallel()
	_, err := lowerSourceAs(t, checkedViewReadsGathered.source, ".ts")
	var gathered *firstLinkFindings
	var notYet *NotYet
	if errors.As(err, &gathered) || !errors.As(err, &notYet) || !strings.Contains(notYet.What, checkedViewReadsGathered.words) {
		t.Fatalf("outside a first link: got %T %v, want one NotYet holding %q", err, err, checkedViewReadsGathered.words)
	}
	lowered, err := lowerFirstLinkTS(t, checkedViewReadsGathered.source, true)
	if err != nil {
		t.Fatal(err)
	}
	// Both sides are read from main.ts: on, never with the test's temporary directory, which ordinary lowering's
	// words carry and cyclesGatherRows takes out (firstLinkLocalSites).
	rows := cyclesGatherRows(lowered)
	local, words := firstLinkLocalSite.ReplaceAllString(notYet.Where, "$1"), firstLinkLocalSite.ReplaceAllString(notYet.What, "$1")
	if len(rows) == 0 || rows[0].Site != local || rows[0].Reason != words || rows[0].Unit != "main.ts first" {
		t.Fatalf("a first link's first row: got %+v, want the stop outside one, %q at %s in main.ts first", rows, words, local)
	}
}
