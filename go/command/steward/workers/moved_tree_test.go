package workers

import (
	"testing"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// Workers on Loom's integrate road builds the candidate's adamic in the run's work tree, and a tracked file rewritten
// there once go build ran fails the step, treeMoved, with a finding on it, before any script runs with it (Adamic
// Loom's condition 1 on #rn5cz2q). Mutant: no status read after the build (the scripts run in a moved tree).
func TestWorkersIsRedOnAWorkTreeMovedAfterItsBuild(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		base := made.Commit(fixtureTree(fixtureRules))
		candidate := made.Commit(map[string]string{verifyScript: failingScript})
		made.Git("checkout", "--quiet", base)
		moving := gate_fixture.MovingTree(*tools, gate_fixture.Ran("go", "build"), verifyScript)
		run := made.VerifyGiven([]steward.Step{workersStep, passes},
			gate_fixture.OnTheRoad(gate_fixture.GoVariables(), base, candidate), gate_fixture.Given{Tools: &moving})
		gate_fixture.FailedTreeMoved(test, run, verifyScript)
	})
}
