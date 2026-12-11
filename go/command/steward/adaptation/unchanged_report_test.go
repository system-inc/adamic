package adaptation

import (
	"testing"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// Adaptation as the line runs it, over a change to adapters without their ledgers and plants, says what it said
// before the steps ran their tools as the thing under test: its report is held to the one it wrote then (#rn5cz2q).
func TestAdaptationReportsAsItDidWithNoCandidate(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(fixtureTree())
	candidate := made.Commit(map[string]string{
		typedAdapter + "/adapt.cjs": "module.exports = { edits: ['types.ts', 'more.ts'] };\n",
	}, scriptedAdapter+"/output.mutants.md")
	run := made.VerifyGiven([]steward.Step{adaptationStep, passes}, gate_fixture.AsTheLineRuns(nil, base),
		gate_fixture.Given{Tools: noTools(test)})
	if run.ExitCode != 1 {
		test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
	}
	gate_fixture.HoldsReport(test, run, AdaptationName, base, candidate)
}
