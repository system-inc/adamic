package lower

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// widenedGatherSay is the words of every finding the programs here make (view_widened_gather_programs_test.go).
const widenedGatherSay = "a read of method say through type Says, which may hold a checked view's value"

// widenedGatherLower lowers source, a .ts program, as one first-link lowering, never again with every element
// read checked, and counts checkViewWidenedReads' runs while it does. A caller sets the count, so it isn't
// parallel.
func widenedGatherLower(test *testing.T, source string) (*ir.Program, int64) {
	test.Helper()
	loaded, loadError := load.Load([]string{writeAgreementSource(test, "main.ts", source)})
	if loadError != nil {
		test.Fatalf("Load: %v", loadError)
	}
	entry := loaded.Files()[0]
	check, release := loaded.Checker(context.Background(), entry)
	test.Cleanup(release)
	var runs atomic.Int64
	viewWidenedReadRuns.Store(&runs)
	defer viewWidenedReadRuns.Store(nil)
	built, lowerWithElementKeyError := lowerWithElementKey(
		&viewElementKey{},
		loaded,
		check,
		entry,
		nil,
		false,
		false,
		ModuleFormatEcmaScript,
		true,
		nil,
	)
	if lowerWithElementKeyError != nil {
		test.Fatal(lowerWithElementKeyError)
	}
	return built.result, runs.Load()
}

// widenedGatherRows is a program's rows checkViewWidenedReads made, each site from its file's base name on.
func widenedGatherRows(program *ir.Program) []ir.Trap {
	var rows []ir.Trap
	for _, row := range firstLinkLocalSites(program) {
		if row.Phase == "checkViewWidenedReads" {
			rows = append(rows, row)
		}
	}
	return rows
}

// Outside a first link, checkViewWidenedReads stops at its first finding, as it did before it gathered: show's
// read of say, never relay's, and no findings gathered (#vkfjcc1, Compiler's condition 2). The gate's job holds
// what lowering makes of these programs to its bytes before the change (TestViewWidenedReadsLowerAsBefore).
func TestViewWidenedReadsStopAtTheFirstOutsideAFirstLink(test *testing.T) {
	test.Parallel()
	_, lowerSourceAsError := lowerSourceAs(test, widenedGatherRelay(""), ".ts")
	var gathered *firstLinkFindings
	var notYet *NotYet
	if errors.As(lowerSourceAsError, &gathered) ||
		!errors.As(lowerSourceAsError, &notYet) ||
		!strings.Contains(notYet.Where, "main.ts:5:") ||
		notYet.What != widenedGatherSay {
		test.Fatalf(
			"want the one NotYet at show's read of say (main.ts:5:) in its words, got %T %v",
			lowerSourceAsError,
			lowerSourceAsError,
		)
	}
}

// A first-link lowering's checkViewWidenedReads gathers every finding of one run, and each after the first is
// Suspect, since an earlier one's trap may take it away (#vkfjcc1, Compiler's conditions 1 and 3). relay's read
// of say holds the cast value only through show's call, so show's trap takes it away: with show trapped before
// the pass, by its own Math.random, relay's read is met no more. The gathered run reports both, relay's Suspect.
// Mutant (the pins job): the gather stopping at the first finding as any other lowering does, and relay's row
// goes missing, as the run again after show's trap no longer meets it.
//
// Not parallel: viewWidenedReadRuns counts every run of checkViewWidenedReads in the process while it's set,
// and no parallel test runs beside a sequential one.
func TestFirstLinkGatheredWidenedReadPastAnEarlierTrapIsSuspect(test *testing.T) {
	program, runs := widenedGatherLower(test, widenedGatherRelay(""))
	rows := widenedGatherRows(program)
	if runs != 1 ||
		len(rows) != 2 ||
		rows[0].Unit != "main.ts show" ||
		rows[0].Suspect ||
		rows[1].Unit != "main.ts relay" ||
		!rows[1].Suspect {
		test.Fatalf(
			"gathered: got %d runs and rows %+v, want one run, show's row and then relay's, Suspect",
			runs,
			rows,
		)
	}
	for _, row := range rows {
		if row.Kind != "NotYet" || row.Echo || row.Reason != widenedGatherSay {
			test.Errorf("a gathered row: got %+v, want a NotYet in the finding's words, no Echo", row)
		}
	}
	if len(program.TrapJudgmentsAbandoned) != 0 {
		test.Errorf("TrapJudgmentsAbandoned: got %+v, want none", program.TrapJudgmentsAbandoned)
	}
	trapped, runs := widenedGatherLower(test, widenedGatherRelay(" console.log(String(Math.random()));"))
	all := firstLinkLocalSites(trapped)
	if rows := widenedGatherRows(
		trapped,
	); runs != 1 || len(rows) != 0 || len(all) != 1 || all[0].Unit != "main.ts show" || all[0].Phase != "Body" {
		test.Fatalf(
			"show trapped before the pass: got %d runs and rows %+v, want show's Body trap alone, relay's read met no more",
			runs,
			all,
		)
	}
}

// A first-link lowering runs checkViewWidenedReads once however many findings it traps, where each trap ran it
// again, some 13 s a run on tsc, past the door's 30 minutes (#vkfjcc1, Compiler's condition 4). Twelve functions
// each read say through Says from a cast value: twelve rows, one run.
// Mutant (the pins job): the gather stopping at the first finding as any other lowering does, and the pass runs
// thirteen times, once for each trap and once more.
//
// Not parallel: viewWidenedReadRuns counts every run of checkViewWidenedReads in the process while it's set,
// and no parallel test runs beside a sequential one.
func TestFirstLinkWidenedReadsRunOnceForEveryFinding(test *testing.T) {
	const count = 12
	program, runs := widenedGatherLower(test, widenedGatherSays(count))
	rows := widenedGatherRows(program)
	if runs != 1 {
		test.Fatalf("checkViewWidenedReads ran %d times for %d rows, want once", runs, len(rows))
	}
	units := map[string]bool{}
	for index, row := range rows {
		units[row.Unit] = true
		if row.Kind != "NotYet" || row.Reason != widenedGatherSay || row.Suspect != (index > 0) {
			test.Errorf("row %d: got %+v, want a NotYet in the finding's words, Suspect past the first", index, row)
		}
	}
	for index := range count {
		if unit := fmt.Sprintf("main.ts say%d", index); !units[unit] {
			test.Errorf("no row for %s among %+v", unit, rows)
		}
	}
	if len(rows) != count {
		test.Errorf("rows: got %d, want %d", len(rows), count)
	}
}

// firstLinkPass takes a gathered run's stops in order: a stop inside a unit an earlier one trapped is passed over,
// a Gap is its own row and abandons the judgment there while the stops after it are still taken, and the pass
// never runs again past a Gap. Gathered with none, it runs again only when a judgment stopped short (rerun).
func TestFirstLinkPassTakesAGatheredRun(test *testing.T) {
	test.Parallel()
	loaded, loadError := load.Load([]string{writeAgreementSource(
		test,
		"main.a",
		"function a(): void {\n\tconsole.log('a');\n}\nfunction b(): void {\n\tconsole.log('b');\n}\nfunction c(): void {\n\tconsole.log('c');\n}\na();\nb();\nc();\n",
	)})
	if loadError != nil {
		test.Fatalf("Load: %v", loadError)
	}
	entry := loaded.Files()[0]
	check, release := loaded.Checker(context.Background(), entry)
	test.Cleanup(release)
	built, lowerWithElementKeyError := lowerWithElementKey(
		&viewElementKey{},
		loaded,
		check,
		entry,
		nil,
		false,
		false,
		ModuleFormatEcmaScript,
		true,
		nil,
	)
	if lowerWithElementKeyError != nil {
		test.Fatal(lowerWithElementKeyError)
	}
	in := func(statement int) string {
		return built.program.Where(entry.Statements.Nodes[statement].Body().AsBlock().Statements.Nodes[0])
	}
	fileOnly := built.result.Source
	rows := len(built.traps)
	reruns := 0
	run := func() error {
		reruns++
		return nil
	}
	gathered := &firstLinkFindings{stops: []error{
		&NotYet{Where: in(0), What: "a stop in a"},
		&NotYet{Where: in(0), What: "a stop in a again"},
		&NotYet{Where: fileOnly, What: "a stop that names only its file"},
		&NotYet{Where: in(1), What: "a stop in b"},
	}, rerun: true}
	if firstLinkPassError := built.firstLinkPass("checkGathered", false, gathered, run); firstLinkPassError != nil {
		test.Fatalf("the gathered run: got %v, want its stops recorded and nil", firstLinkPassError)
	}
	recorded := built.traps[rows:]
	if reruns != 0 ||
		len(recorded) != 3 ||
		recorded[0].Unit != "main.a a" ||
		recorded[0].Suspect ||
		recorded[1].Kind != "Gap" ||
		recorded[1].Site != fileOnly ||
		!recorded[1].Suspect ||
		recorded[2].Unit != "main.a b" ||
		!recorded[2].Suspect {
		test.Fatalf(
			"the gathered run: got %d runs again and rows %+v, want none, a's row, a Gap, then b's, Suspect past the first",
			reruns,
			recorded,
		)
	}
	want := ir.TrapJudgmentAbandoned{Pass: "checkGathered", Site: fileOnly, Why: "Gap"}
	if got := built.result.TrapJudgmentsAbandoned; len(got) != 1 || got[0] != want {
		test.Fatalf("TrapJudgmentsAbandoned: got %+v, want %+v", got, want)
	}
	if firstLinkPassError := built.firstLinkPass(
		"checkShort",
		false,
		&firstLinkFindings{stops: []error{&NotYet{Where: in(2), What: "a stop in c"}}, rerun: true},
		run,
	); firstLinkPassError != nil {
		test.Fatalf("the run that stopped short: got %v, want its stop recorded and nil", firstLinkPassError)
	}
	if last := built.traps[len(built.traps)-1]; reruns != 1 || last.Unit != "main.a c" {
		test.Fatalf(
			"the run that stopped short: got %d runs again and last row %+v, want one, after c's row",
			reruns,
			last,
		)
	}
}
