package lower

import (
	"errors"
	"reflect"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// rangeUnionGathered is firstLinkHelperLowering's lowering with a narrow of an untyped union local, the narrow
// checkRangeUnionReads stops (TestRangeUnionNarrowStops), put first in each function of in, and a run of the pass
// that counts how many times firstLinkPass runs it again.
func rangeUnionGathered(
	test *testing.T,
	in func(width, other int, helpers []int) []int,
) (built *lowering, width, other int, helpers []int, run func() error, runs *int) {
	test.Helper()
	built, width, other, helpers = firstLinkHelperLowering(test)
	for _, function := range in(width, other, helpers) {
		held := len(built.result.Locals)
		built.result.Locals = append(built.result.Locals, ir.Local{Name: "held", Type: ir.Union, Function: function})
		built.result.Functions[function].Body = append(
			[]ir.Statement{ir.Evaluate{Value: ir.Narrow{Value: ir.Read{Local: held, Of: ir.Union}, To: ir.Object}}},
			built.result.Functions[function].Body...,
		)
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
func TestFirstLinkRangeUnionReadsGatherEveryFinding(test *testing.T) {
	test.Parallel()
	built, _, _, _, run, runs := rangeUnionGathered(
		test,
		func(width, other int, helpers []int) []int { return []int{helpers[0], other} },
	)
	rows := len(built.traps)
	if firstLinkPassError := built.firstLinkPass("checkRangeUnionReads", false, run(), run); firstLinkPassError != nil {
		test.Fatalf("the pass: got %v, want its stops recorded and nil", firstLinkPassError)
	}
	recorded := firstLinkLocalSites(&ir.Program{Traps: built.traps[rows:]})
	if *runs != 2 || len(recorded) != 2 || recorded[0].Suspect || !recorded[1].Suspect {
		test.Fatalf("got %d runs and rows %+v, want 2 runs, two rows, the second Suspect", *runs, recorded)
	}
	units := map[string]bool{recorded[0].Unit: true, recorded[1].Unit: true}
	if !units["main.ts width"] || !units["main.ts other"] {
		test.Errorf("rows %+v, want width's, through its helper, and other's", recorded)
	}
	if got := built.result.TrapJudgmentsAbandoned; len(got) != 0 {
		test.Errorf("TrapJudgmentsAbandoned: got %+v, want none", got)
	}
	if got := built.result.TrapRepeatsPassedOver; len(got) != 0 {
		test.Errorf("TrapRepeatsPassedOver: got %+v, want none: each finding's code was trapped", got)
	}
}

// A helper a live unit uses too keeps its code when its maker traps (first_link_helpers.go), so its range-union
// narrow is met again in the run again, to_string_hint's shape on tsc (a helper made by a closure, with live
// callers, utilities.ts:8630:39): it's passed over and counted, never a Gap that abandons the judgment. other is
// given a call of width's first helper, whose narrow names width. Mutant (first-link-range-union-gathered.mutants.md,
// B): the run again dropped, so the helper's narrow is recorded once and never seen again, its repeat uncounted.
func TestFirstLinkRangeUnionRepeatInALiveHelperIsCounted(test *testing.T) {
	test.Parallel()
	built, width, other, helpers, run, runs := rangeUnionGathered(
		test,
		func(width, other int, helpers []int) []int { return []int{helpers[0]} },
	)
	shared := built.result.Functions[helpers[0]]
	held := len(built.result.Locals)
	built.result.Locals = append(built.result.Locals, ir.Local{Name: "argument", Type: ir.Union, Function: other})
	built.result.Functions[other].Body = append([]ir.Statement{ir.Evaluate{Value: ir.Call{
		Function:  helpers[0],
		Arguments: []ir.Expression{ir.Read{Local: held, Of: ir.Union}},
		Returns:   shared.Returns,
	}}}, built.result.Functions[other].Body...)
	rows := len(built.traps)
	if firstLinkPassError := built.firstLinkPass("checkRangeUnionReads", false, run(), run); firstLinkPassError != nil {
		test.Fatalf("the pass: got %v, want its stop recorded and nil", firstLinkPassError)
	}
	recorded := firstLinkLocalSites(&ir.Program{Traps: built.traps[rows:]})
	if *runs != 2 || len(recorded) != 1 || recorded[0].Unit != "main.ts width" || recorded[0].Kind != "NotYet" {
		test.Fatalf("got %d runs and rows %+v, want 2 runs and width's one NotYet", *runs, recorded)
	}
	if got := built.result.TrapJudgmentsAbandoned; len(got) != 0 {
		test.Errorf("TrapJudgmentsAbandoned: got %+v, want none: a repeat is no Gap", got)
	}
	site := built.program.Where(built.functionNodes[width])
	want := []ir.TrapRepeatPassedOver{{
		Pass:  "checkRangeUnionReads",
		Site:  site,
		Words: built.traps[rows].Kind + ": " + built.traps[rows].Reason,
		Count: 1,
	}}
	if got := built.result.TrapRepeatsPassedOver; !reflect.DeepEqual(got, want) {
		test.Errorf("TrapRepeatsPassedOver: got %+v, want %+v", got, want)
	}
	if firstLinkStubBody(built.result.Functions[helpers[0]].Body) {
		test.Error("the helper other uses too is stubbed, so this pins nothing about a live helper")
	}
}

// Outside a first link checkRangeUnionReads stops at its first finding, a NotYet, never gathered findings, and it's
// the first a first link gathers: the same pass over the same IR, its first-link switch off.
func TestRangeUnionReadsStopAtTheFirstOutsideAFirstLink(test *testing.T) {
	test.Parallel()
	built, _, _, _, _, _ := rangeUnionGathered(
		test,
		func(width, other int, helpers []int) []int { return []int{helpers[0], other} },
	)
	var gathered *firstLinkFindings
	if checkRangeUnionReadsError := built.checkRangeUnionReads(); !errors.As(checkRangeUnionReadsError, &gathered) ||
		len(gathered.stops) != 2 {
		test.Fatalf(
			"a first link: got %T %v, want two findings gathered",
			checkRangeUnionReadsError,
			checkRangeUnionReadsError,
		)
	}
	built.firstLinkTraps = false
	checkRangeUnionReadsError := built.checkRangeUnionReads()
	var notYet *NotYet
	var stillGathered *firstLinkFindings
	if errors.As(checkRangeUnionReadsError, &stillGathered) ||
		!errors.As(checkRangeUnionReadsError, &notYet) ||
		checkRangeUnionReadsError.Error() != gathered.stops[0].Error() {
		test.Fatalf(
			"outside a first link: got %T %v, want the first finding alone, %v",
			checkRangeUnionReadsError,
			checkRangeUnionReadsError,
			gathered.stops[0],
		)
	}
}
