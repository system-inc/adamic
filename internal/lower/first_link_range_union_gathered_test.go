package lower

import (
	"errors"
	"testing"

	"github.com/system-inc/adamic/internal/ir"
)

// rangeUnionGathered is firstLinkHelperLowering's lowering with a narrow of an untyped union local, the narrow
// checkRangeUnionReads stops (TestRangeUnionNarrowStops), put first in each function of in, and a run of the pass
// that counts how many times firstLinkPass runs it again.
func rangeUnionGathered(t *testing.T, in func(width, other int, helpers []int) []int) (built *lowering, width, other int, helpers []int, run func() error, runs *int) {
	t.Helper()
	built, width, other, helpers = firstLinkHelperLowering(t)
	for _, function := range in(width, other, helpers) {
		held := len(built.result.Locals)
		built.result.Locals = append(built.result.Locals, ir.Local{Name: "held", Type: ir.Union, Function: function})
		built.result.Functions[function].Body = append([]ir.Statement{ir.Evaluate{Value: ir.Narrow{Value: ir.Read{Local: held, Of: ir.Union}, To: ir.Object}}}, built.result.Functions[function].Body...)
	}
	runs = new(int)
	run = func() error {
		*runs++
		return built.checkRangeUnionReads()
	}
	return built, width, other, helpers, run, runs
}

// A first-link lowering's checkRangeUnionReads gathers every finding of one run (#wavembw wall 12 A): a narrow in
// width's first range_field_read helper, which names width, its maker, and one in other, both recorded from the
// one run, other's Suspect past the first, and the pass runs again once to see nothing new, two runs where it ran
// once for each finding and once more. Mutant (first-link-range-union-gathered.mutants.md, A): the gather off in
// trap mode, so the pass stops at its first finding and firstLinkPass runs it again for the next, three runs, and
// other's row isn't Suspect.
func TestFirstLinkRangeUnionReadsGatherEveryFinding(t *testing.T) {
	t.Parallel()
	built, _, _, _, run, runs := rangeUnionGathered(t, func(width, other int, helpers []int) []int { return []int{helpers[0], other} })
	rows := len(built.traps)
	if err := built.firstLinkPass("checkRangeUnionReads", false, run(), run); err != nil {
		t.Fatalf("the pass: got %v, want its stops recorded and nil", err)
	}
	recorded := firstLinkLocalSites(&ir.Program{Traps: built.traps[rows:]})
	if *runs != 2 || len(recorded) != 2 || recorded[0].Suspect || !recorded[1].Suspect {
		t.Fatalf("got %d runs and rows %+v, want 2 runs, two rows, the second Suspect", *runs, recorded)
	}
	units := map[string]bool{recorded[0].Unit: true, recorded[1].Unit: true}
	if !units["main.ts width"] || !units["main.ts other"] {
		t.Errorf("rows %+v, want width's, through its helper, and other's", recorded)
	}
	if got := built.result.TrapJudgmentsAbandoned; len(got) != 0 {
		t.Errorf("TrapJudgmentsAbandoned: got %+v, want none", got)
	}
	if got := built.result.TrapRepeatsPassedOver; len(got) != 0 {
		t.Errorf("TrapRepeatsPassedOver: got %+v, want none: each finding's code was trapped", got)
	}
}

// A helper a live unit uses too keeps its code when its maker traps (first_link_helpers.go), to_string_hint's shape
// on tsc (a helper made by a closure, with live callers, utilities.ts:8630:39). Its range-union narrow is a stop at each
// of its live owners (stopWheres, #wavembw wall 14, Compiler's ruling): width, which made it, and other, given a call
// of it, both trapped in one run, the helper stubbed with them, and the run again meets nothing: no repeat, no Gap.
// Mutant (first-link-range-union-gathered.mutants.md, B): the run again dropped, one run where it wants two.
func TestFirstLinkRangeUnionStopInALiveHelperTrapsEveryOwner(t *testing.T) {
	t.Parallel()
	built, _, other, helpers, run, runs := rangeUnionGathered(t, func(width, other int, helpers []int) []int { return []int{helpers[0]} })
	shared := built.result.Functions[helpers[0]]
	held := len(built.result.Locals)
	built.result.Locals = append(built.result.Locals, ir.Local{Name: "argument", Type: ir.Union, Function: other})
	built.result.Functions[other].Body = append([]ir.Statement{ir.Evaluate{Value: ir.Call{Function: helpers[0], Arguments: []ir.Expression{ir.Read{Local: held, Of: ir.Union}}, Returns: shared.Returns}}}, built.result.Functions[other].Body...)
	rows := len(built.traps)
	if err := built.firstLinkPass("checkRangeUnionReads", false, run(), run); err != nil {
		t.Fatalf("the pass: got %v, want its stops recorded and nil", err)
	}
	recorded := firstLinkLocalSites(&ir.Program{Traps: built.traps[rows:]})
	if *runs != 2 || len(recorded) != 2 || recorded[0].Unit != "main.ts width" || recorded[1].Unit != "main.ts other" || recorded[0].Suspect || !recorded[1].Suspect {
		t.Fatalf("got %d runs and rows %+v, want 2 runs, width's row and other's, the second Suspect", *runs, recorded)
	}
	if got := built.result.TrapJudgmentsAbandoned; len(got) != 0 {
		t.Errorf("TrapJudgmentsAbandoned: got %+v, want none", got)
	}
	if got := built.result.TrapRepeatsPassedOver; len(got) != 0 {
		t.Errorf("TrapRepeatsPassedOver: got %+v, want none: every owner was trapped", got)
	}
	if !firstLinkStubBody(built.result.Functions[helpers[0]].Body) {
		t.Errorf("the helper width and other use: got %+v, want it stubbed with them", built.result.Functions[helpers[0]].Body)
	}
}

// Outside a first link checkRangeUnionReads stops at its first finding, a NotYet, never gathered findings, and it's
// the first a first link gathers: the same pass over the same IR, its first-link switch off.
func TestRangeUnionReadsStopAtTheFirstOutsideAFirstLink(t *testing.T) {
	t.Parallel()
	built, _, _, _, _, _ := rangeUnionGathered(t, func(width, other int, helpers []int) []int { return []int{helpers[0], other} })
	var gathered *firstLinkFindings
	if err := built.checkRangeUnionReads(); !errors.As(err, &gathered) || len(gathered.stops) != 2 {
		t.Fatalf("a first link: got %T %v, want two findings gathered", err, err)
	}
	built.firstLinkTraps = false
	err := built.checkRangeUnionReads()
	var notYet *NotYet
	var stillGathered *firstLinkFindings
	if errors.As(err, &stillGathered) || !errors.As(err, &notYet) || err.Error() != gathered.stops[0].Error() {
		t.Fatalf("outside a first link: got %T %v, want the first finding alone, %v", err, err, gathered.stops[0])
	}
}
