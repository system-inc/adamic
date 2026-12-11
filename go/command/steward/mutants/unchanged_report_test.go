package mutants

import (
	"testing"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// Mutants as the line runs it, over a change declaring rows that give no evidence, says what it said before the steps
// ran their tools as the thing under test: its report is held to the one it wrote then (#rn5cz2q).
func TestMutantsReportsAsItDidWithNoCandidate(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		base := made.Commit(fixtureTree())
		candidate := made.Commit(map[string]string{
			declarationPath: declaration(
				mutantRow("A", caughtPath, "TestStandinDouble", runDouble),
				mutantRow("B", uncaughtPath, "TestStandinDouble", runDouble),
				mutantRow("C", caughtPath, "TestStandinDoubleOfZero", "go test -count=1 ./double/"),
				mutantRow("D", stalePath, "TestStandinDouble", runDouble),
			),
		})
		run := made.VerifyGiven([]steward.Step{mutantsStep, passes},
			gate_fixture.AsTheLineRuns(gate_fixture.GoVariables(), base), gate_fixture.Given{Tools: tools})
		if run.ExitCode != 1 {
			test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
		}
		gate_fixture.HoldsReport(test, run, MutantsName, base, candidate)
	})
}
