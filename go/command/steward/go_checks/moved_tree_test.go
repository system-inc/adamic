package go_checks

import (
	"maps"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// roadModule is newModule for a test on the road, its checkoutPath naming the test rather than the checkout: the
// library's work tree is made with `git read-tree <candidate>`, so the candidate's name is in a recorded run, and a
// file naming the checkout's temporary directory would give it another name each run. The top test's name, the same in
// its recorded and its real run, still keeps the package's content its own, so go's cache never answers it from another
// test's checkout.
func roadModule(test *testing.T, files map[string]string) (gate_fixture.Repository, string) {
	test.Helper()
	made := gate_fixture.NewRepository(test)
	tree := map[string]string{
		"go.mod":     goModule,
		thingPath:    thingClean,
		checkoutPath: "package thing\n\n// This checkout is the test " + strings.Split(test.Name(), "/")[0] + "'s.\n",
	}
	maps.Copy(tree, files)
	return made, made.Commit(tree)
}

// Build on Loom's integrate road compiles the candidate in the run's work tree while the checkout holds the base, and a
// tracked file rewritten there once go build ran fails the step, treeMoved, with a finding on it, before what go said
// is judged (Adamic Loom's condition 1 on #rn5cz2q). Mutant: no status read after go (Build judges go's words of a
// moved tree).
func TestBuildIsRedOnAWorkTreeMovedAfterItsGo(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made, base := roadModule(test, nil)
		candidate := made.Commit(map[string]string{thingPath: thingUndefined})
		made.Git("checkout", "--quiet", base)
		moving := gate_fixture.MovingTree(*tools, gate_fixture.Ran("go", "build"), thingPath)
		run := made.VerifyGiven([]steward.Step{buildStep},
			gate_fixture.OnTheRoad(gate_fixture.GoVariables(), base, candidate), gate_fixture.Given{Tools: &moving})
		gate_fixture.FailedTreeMoved(test, run, thingPath)
	})
}

// Vet on Loom's integrate road vets the candidate in the run's work tree, and a tracked file rewritten there once go
// vet ran fails the step, treeMoved, with a finding on it, before what go said is judged. Mutant: no status read after
// go (Vet judges go's words of a moved tree).
func TestVetIsRedOnAWorkTreeMovedAfterItsGo(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made, base := roadModule(test, nil)
		candidate := made.Commit(map[string]string{sayPath: sayWrongVerb})
		made.Git("checkout", "--quiet", base)
		moving := gate_fixture.MovingTree(*tools, gate_fixture.Ran("go", "vet"), sayPath)
		run := made.VerifyGiven([]steward.Step{vetStep},
			gate_fixture.OnTheRoad(gate_fixture.GoVariables(), base, candidate), gate_fixture.Given{Tools: &moving})
		gate_fixture.FailedTreeMoved(test, run, sayPath)
	})
}

// Build on Loom's integrate road judges the candidate's code, not the checkout's: with the checkout at a base that
// compiles and the candidate holding a compile error, Build is red at the candidate's line. Mutant: go run in the
// checkout rather than as the thing under test (Build passes on the base's code).
func TestBuildOnTheRoadJudgesTheCandidatesCode(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made, base := roadModule(test, nil)
		candidate := made.Commit(map[string]string{thingPath: thingUndefined})
		made.Git("checkout", "--quiet", base)
		run := made.VerifyGiven([]steward.Step{buildStep},
			gate_fixture.OnTheRoad(gate_fixture.GoVariables(), base, candidate), gate_fixture.Given{Tools: tools})
		if run.ExitCode != 1 || len(run.Findings) != 1 || run.Findings[0].Place() != thingPath+":5 Build" {
			test.Errorf("verify exited %d with findings %v, want 1 and one at %s:5\n%s", run.ExitCode,
				gate_fixture.Places(run.Findings), thingPath, run.Said())
		}
	})
}
