package go_checks

import (
	"testing"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// Build as the line runs it, over a change with a compile error, says what it said before its tools ran as the thing
// under test: its report is held to the one it wrote then (#rn5cz2q). Mutant: Build's failure in other words (the
// report differs).
func TestBuildReportsAsItDidWithNoCandidate(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made, base := newModule(test, nil)
		broken := made.Commit(map[string]string{thingPath: thingUndefined})
		run := made.VerifyGiven([]steward.Step{buildStep}, gate_fixture.AsTheLineRuns(gate_fixture.GoVariables(), base),
			gate_fixture.Given{Tools: tools})
		if run.ExitCode != 1 {
			test.Fatalf("verify exited %d over a compile error, want 1\n%s", run.ExitCode, run.Said())
		}
		gate_fixture.HoldsReport(test, run, BuildName, base, broken)
	})
}

// Vet as the line runs it, over a change with a wrong printf verb, says what it said before its tools ran as the thing
// under test: its report is held to the one it wrote then (#rn5cz2q).
func TestVetReportsAsItDidWithNoCandidate(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made, base := newModule(test, nil)
		wrong := made.Commit(map[string]string{sayPath: sayWrongVerb})
		run := made.VerifyGiven([]steward.Step{vetStep}, gate_fixture.AsTheLineRuns(gate_fixture.GoVariables(), base),
			gate_fixture.Given{Tools: tools})
		if run.ExitCode != 1 {
			test.Fatalf("verify exited %d over a wrong printf verb, want 1\n%s", run.ExitCode, run.Said())
		}
		gate_fixture.HoldsReport(test, run, VetName, base, wrong)
	})
}
