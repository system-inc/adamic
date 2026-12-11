package a_check

import (
	"testing"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// ACheck as the line runs it, over a change adding an unheaded program with a type error, says what it said before its
// tools ran as the thing under test: its report is held to the one it wrote then (#rn5cz2q).
func TestACheckReportsAsItDidWithNoCandidate(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		base := made.Commit(fixtureTree(fixtureRules))
		candidate := made.Commit(map[string]string{"programs/mistyped.a": "// counts the ones\n" + mistypedProgram})
		run := made.VerifyGiven([]steward.Step{aCheckStep, passes},
			gate_fixture.AsTheLineRuns(gate_fixture.GoVariables(), base), gate_fixture.Given{Tools: tools})
		if run.ExitCode != 1 {
			test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
		}
		gate_fixture.HoldsReport(test, run, ACheckName, base, candidate)
	})
}
