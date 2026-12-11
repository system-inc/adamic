package cohere_check

import (
	"path/filepath"
	"testing"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// CohereCheck on Loom's integrate road runs cohere over the run's work tree, and a tracked file rewritten there once
// cohere ran fails the step, treeMoved, with a finding on it, before its records, which name the tree's files by their
// place on the disk, are read (Adamic Loom's condition 1 on #rn5cz2q). Mutant: no status read after cohere (its records
// are judged of a moved tree).
func TestCohereCheckIsRedOnAWorkTreeMovedAfterCohere(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made, base, candidate := changeTouchingThing(test, longLine+"\n"+elsewhere+"\n"+gapSummaries)
		made.Git("checkout", "--quiet", base)
		moving := gate_fixture.MovingTree(*tools, gate_fixture.Ran(scratchBinary, "--no-fix"), "code/thing.go")
		variables := gate_fixture.OnTheRoad(gate_fixture.GoVariables("GOFLAGS=-mod=nonsense",
			"GOWORK="+filepath.Join(test.TempDir(), "missing.work")), base, candidate)
		run := made.VerifyGiven([]steward.Step{cohereCheckStep, passes}, variables, gate_fixture.Given{Tools: &moving})
		gate_fixture.FailedTreeMoved(test, run, "code/thing.go")
	})
}
