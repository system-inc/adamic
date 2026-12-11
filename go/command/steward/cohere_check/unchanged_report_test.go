package cohere_check

import (
	"path/filepath"
	"testing"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// CohereCheck as the line runs it, over a change whose Go file cohere finds a long line in, says what it said before
// its tools ran as the thing under test: its report is held to the one it wrote then (#rn5cz2q).
func TestCohereCheckReportsAsItDidWithNoCandidate(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made, base, candidate := changeTouchingThing(test, longLine+"\n"+elsewhere+"\n"+gapSummaries)
		variables := gate_fixture.AsTheLineRuns(gate_fixture.GoVariables("GOFLAGS=-mod=nonsense",
			"GOWORK="+filepath.Join(test.TempDir(), "missing.work")), base)
		run := made.VerifyGiven([]steward.Step{cohereCheckStep, passes}, variables, gate_fixture.Given{Tools: tools})
		if run.ExitCode != 1 {
			test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
		}
		gate_fixture.HoldsReport(test, run, CohereCheckName, base, candidate)
	})
}
