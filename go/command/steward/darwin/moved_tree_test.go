package darwin

import (
	"testing"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// DarwinVet on Loom's integrate road vets the candidate in the run's work tree, and a tracked file rewritten there once
// go vet ran fails the step, treeMoved, with a finding on it, before what go said is judged (Adamic Loom's condition 1
// on #rn5cz2q). Mutant: no status read after go vet (DarwinVet judges go's words of a moved tree).
func TestDarwinVetIsRedOnAWorkTreeMovedAfterItsGo(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := darwinTree(test, nil)
		base := made.Git("rev-parse", "HEAD")
		candidate := made.Commit(map[string]string{witnessPath: undefinedCall("apple")})
		made.Git("checkout", "--quiet", base)
		moving := gate_fixture.MovingTree(*tools, gate_fixture.Ran("go", "vet"), witnessPath)
		run := made.VerifyGiven([]steward.Step{vetStep},
			gate_fixture.OnTheRoad(gate_fixture.GoVariables(), base, candidate), gate_fixture.Given{Tools: &moving})
		gate_fixture.FailedTreeMoved(test, run, witnessPath)
	})
}

// Darwin on Loom's integrate road lists the leg's closure in the run's work tree, and a tracked file rewritten there
// once go list ran fails the step, treeMoved, with a finding on it, before its directories are read into the
// darwinPaths. Mutant: no status read after go list (the darwinPaths are computed of a moved tree).
func TestDarwinIsRedOnAWorkTreeMovedAfterItsGoList(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made, base := recordsBase(test, nil)
		candidate := made.Commit(appleEdit)
		made.Git("checkout", "--quiet", base)
		moving := gate_fixture.MovingTree(*tools, gate_fixture.Ran("go", "list"), "go/internal/apple/apple.go")
		run := made.VerifyGiven([]steward.Step{darwinStep, passes},
			gate_fixture.OnTheRoad(gate_fixture.GoVariables(), base, candidate), gate_fixture.Given{
				Tools:     &moving,
				Flags:     []steward.Flag{RecordsFlag},
				Arguments: []string{"--" + RecordsFlag.Name, test.TempDir()},
			})
		gate_fixture.FailedTreeMoved(test, run, "go/internal/apple/apple.go")
	})
}
