package lower

import (
	"reflect"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// A gathered judging pass that meets a stop again in a later run, at a site it recorded with the same words, passes
// it over and counts it, where it was a Gap that abandoned the judgment (#wavembw wall 12 A, Compiler's ruling): on
// tsc's first link findCycles met "a dynamic-shape object in a graph program" at utilities.ts:7866:13 in every run,
// a finding the program's shared types make, which its unit's trap can't take away. No small source program was
// found whose finding outlives its unit's trap, so these rows drive firstLinkPass with hand-built firstLinkFindings
// over a real first-link lowering (firstLinkHelperLowering), as view_widened_gather_test.go does: the pass's first
// run is the err handed in, and each run again is run's.

// A repeat is passed over: shared, at width, is met in every run, and a stop at other is met from the second. The
// first run traps width; the second passes shared over and records other's stop; the third meets only what was
// recorded, so the pass ends, with no Gap and no abandonment, shared counted twice and other's stop once, and other's
// row Suspect, past a repeat. Mutant (first-link-gathered-repeat.mutants.md, B): the pass-over removed, and the
// second run's shared is a Gap again, which abandons the judgment.
func TestFirstLinkGatheredRepeatIsPassedOver(test *testing.T) {
	test.Parallel()
	built, width, other, _ := firstLinkHelperLowering(test)
	inWidth, inOther := built.program.Where(built.functionNodes[width]), built.program.Where(built.functionNodes[other])
	shared := &NotYet{Where: inWidth, What: "a dynamic-shape object in a graph program"}
	runs := 0
	run := func() error {
		runs++
		return &firstLinkFindings{stops: []error{shared, &NotYet{Where: inOther, What: "a stop in other"}}, rerun: true}
	}
	rows := len(built.traps)
	if firstLinkPassError := built.firstLinkPass(
		"findCycles",
		false,
		&firstLinkFindings{stops: []error{shared}, rerun: true},
		run,
	); firstLinkPassError != nil {
		test.Fatalf("the pass: got %v, want its stops recorded and nil", firstLinkPassError)
	}
	recorded := built.traps[rows:]
	if runs != 2 ||
		len(recorded) != 2 ||
		recorded[0].Unit != "main.ts width" ||
		recorded[0].Kind != "NotYet" ||
		recorded[0].Suspect ||
		recorded[1].Unit != "main.ts other" ||
		recorded[1].Kind != "NotYet" ||
		!recorded[1].Suspect {
		test.Fatalf(
			"got %d runs again and rows %+v, want 2, width's NotYet, then other's, Suspect past the repeat",
			runs,
			recorded,
		)
	}
	if got := built.result.TrapJudgmentsAbandoned; len(got) != 0 {
		test.Errorf("TrapJudgmentsAbandoned: got %+v, want none: a repeat is no Gap", got)
	}
	want := []ir.TrapRepeatPassedOver{
		{Pass: "findCycles", Site: inWidth, Words: recorded[0].Kind + ": " + recorded[0].Reason, Count: 2},
		{Pass: "findCycles", Site: inOther, Words: recorded[1].Kind + ": " + recorded[1].Reason, Count: 1},
	}
	if got := built.result.TrapRepeatsPassedOver; !reflect.DeepEqual(got, want) {
		test.Errorf("TrapRepeatsPassedOver: got %+v, want %+v", got, want)
	}
}

// The key is the site and the words both: a stop at a site the pass recorded, with other words, is a new finding,
// recorded as its unit's row, width trapped already, and then met again as a repeat. Mutant
// (first-link-gathered-repeat.mutants.md, A): the key reduced to the site alone, and the new finding is passed over
// as a repeat, its row missing.
func TestFirstLinkGatheredNewWordsAtARecordedSiteAreRecorded(test *testing.T) {
	test.Parallel()
	built, width, _, _ := firstLinkHelperLowering(test)
	inWidth := built.program.Where(built.functionNodes[width])
	runs := 0
	run := func() error {
		runs++
		return &firstLinkFindings{
			stops: []error{&NotYet{Where: inWidth, What: "another finding at the same site"}},
			rerun: true,
		}
	}
	rows := len(built.traps)
	if firstLinkPassError := built.firstLinkPass("findCycles", false, &firstLinkFindings{
		stops: []error{&NotYet{Where: inWidth, What: "a dynamic-shape object in a graph program"}},
		rerun: true,
	}, run); firstLinkPassError != nil {
		test.Fatalf("the pass: got %v, want its stops recorded and nil", firstLinkPassError)
	}
	recorded := built.traps[rows:]
	if runs != 2 ||
		len(recorded) != 2 ||
		recorded[1].Unit != "main.ts width" ||
		recorded[1].Reason != "another finding at the same site" ||
		recorded[1].Kind != "NotYet" ||
		recorded[1].Echo {
		test.Fatalf(
			"got %d runs again and rows %+v, want 2, width's first finding, then the other words as width's row",
			runs,
			recorded,
		)
	}
	if got := built.result.TrapJudgmentsAbandoned; len(got) != 0 {
		test.Errorf("TrapJudgmentsAbandoned: got %+v, want none", got)
	}
	want := []ir.TrapRepeatPassedOver{
		{Pass: "findCycles", Site: inWidth, Words: "NotYet: another finding at the same site", Count: 1},
	}
	if got := built.result.TrapRepeatsPassedOver; !reflect.DeepEqual(got, want) {
		test.Errorf("TrapRepeatsPassedOver: got %+v, want %+v", got, want)
	}
}
