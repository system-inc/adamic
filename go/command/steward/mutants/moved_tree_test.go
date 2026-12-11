package mutants

import (
	"testing"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// Mutants on Loom's integrate road links each row's checkout to the submodules of the run's work tree, and a tracked
// file rewritten there before it reads them fails the step, treeMoved, with a finding on it, before any row runs
// (Adamic Loom's condition 1 on #rn5cz2q). The move stands between git naming the work tree's top and the step's
// first read of it. Mutant: no status read before the rows (each row runs over a moved tree and is judged).
func TestMutantsIsRedOnAWorkTreeMovedBeforeItsRows(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		base := made.Commit(fixtureTree())
		candidate := made.Commit(map[string]string{
			declarationPath: declaration(
				mutantRow("A", caughtPath, "TestStandinDouble", runDouble),
				mutantRow("B", uncaughtPath, "TestStandinDouble", runDouble),
			),
		})
		made.Git("checkout", "--quiet", base)
		moving := gate_fixture.MovingTree(*tools, gate_fixture.Ran("git", "rev-parse"), declarationPath)
		run := made.VerifyGiven([]steward.Step{mutantsStep, passes},
			gate_fixture.OnTheRoad(gate_fixture.GoVariables(), base, candidate), gate_fixture.Given{Tools: &moving})
		gate_fixture.FailedTreeMoved(test, run, declarationPath)
	})
}
