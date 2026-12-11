package admission_delta

import (
	"testing"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// AdmissionDelta as the line runs it, over a compiler change whose delta admits a program that disagrees with Node,
// says what it said before the steps ran their tools as the thing under test: its report is held to the one it wrote
// then (#rn5cz2q).
func TestAdmissionDeltaReportsAsItDidWithNoCandidate(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		base := made.Commit(fixtureTree(manifestStandIn, deltaStandIn(failingDelta, 1)))
		candidate := made.Commit(compilerChange)
		run := made.VerifyGiven([]steward.Step{admissionDeltaStep, passes},
			gate_fixture.AsTheLineRuns(gate_fixture.GoVariables(), base),
			gate_fixture.Given{Tools: tools, Events: AdmissionDeltaEvents})
		if run.ExitCode != 1 {
			test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
		}
		gate_fixture.HoldsReport(test, run, AdmissionDeltaName, base, candidate)
	})
}
