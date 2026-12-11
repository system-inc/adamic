package gate

import (
	"slices"
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// A tool that moves the same path in a fill of main and in a merge of a change onto main records the same TreeMoved
// finding in both, its rule, file and words byte for byte, with nothing of the run in it: no commit, no work tree, no
// event. Loom's judge charges a TreeMoved to the change only when main's fill, run the same way, didn't move the same
// path (Adamic Loom's condition on #rn5cz2q), and it can match the two only by that finding. The tool is the machine's
// git, which only reads the test's own repository and writes the run's work tree. Mutant: the finding's words name
// the commit judged (the fill's and the merge's differ).
func TestATreeMovedFindingIsTheSameOnAFillOfMainAndAMergeOntoIt(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(map[string]string{"notes.txt": "notes\n"})
	merge := made.Commit(map[string]string{"change.txt": "change\n"})
	made.Git("checkout", "--quiet", base)
	steps := []steward.Step{
		// A step that judges and passes, since the library refuses a merge in which none did.
		{Name: "Judged", Phase: report.PhaseCheck, Run: func(*steward.Context) error { return nil }},
		{Name: "Mover", Phase: report.PhaseCheck, Run: func(stepContext *steward.Context) error {
			if _, rootError := JudgedRoot(stepContext); rootError != nil {
				return rootError
			}
			return TreeUnmoved(stepContext)
		}},
	}
	movedBy := func(event report.RunEvent, candidate string) []gate_fixture.Reported {
		test.Helper()
		moving := gate_fixture.MovingTree(steward.FromProcess().Tools, gate_fixture.Ran("git", "rev-parse"),
			"notes.txt")
		variables := gate_fixture.OnTheRoad(gate_fixture.GitVariables(), base, candidate)
		variables[steward.VariableEvent] = string(event)
		run := made.VerifyGiven(steps, variables, gate_fixture.Given{Tools: &moving})
		if run.ExitCode != 1 || len(run.Findings) != 1 || run.Findings[0].Place() != "notes.txt TreeMoved" {
			test.Fatalf("a %s exited %d with findings %v, want 1 and one TreeMoved at notes.txt\n%s", event,
				run.ExitCode, gate_fixture.Places(run.Findings), run.Said())
		}
		return run.Findings
	}
	fill := movedBy(report.RunEventFill, base)
	land := movedBy(report.RunEventLand, merge)
	if !slices.EqualFunc(fill, land, func(left gate_fixture.Reported, right gate_fixture.Reported) bool {
		return left.Place() == right.Place() && left.Message == right.Message
	}) {
		test.Errorf("the fill found %v (%q) and the merge %v (%q), want the same TreeMoved finding",
			gate_fixture.Places(fill), fill[0].Message, gate_fixture.Places(land), land[0].Message)
	}
}
