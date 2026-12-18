package go_checks

import (
	"maps"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// changeModule is newModule for a test that names a change commit, its checkoutPath naming the test rather than the
// checkout: the library copies the change's tree into a scratch of the run's, so a file naming the checkout's
// temporary directory would give the copy another name each run. The top test's name, the same in its recorded and its
// real run, still keeps the package's content its own, so go's cache never answers it from another test's tree.
func changeModule(test *testing.T, files map[string]string) (gate_fixture.Repository, string) {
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

// Build judges the change's code, never the checkout's: with the checkout at a base that builds and the change named
// as one that doesn't, the build is red at the change's line, since its go runs in the change's tree. Mutant: Build
// runs outside gate.InJudgedTree, go builds the clean checkout, exit 0.
func TestBuildJudgesTheChangesCodeNeverTheCheckouts(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made, base := changeModule(test, nil)
		candidate := made.Commit(map[string]string{thingPath: thingUndefined})
		made.Git("checkout", "--quiet", base)
		run := made.VerifyGiven([]steward.Step{buildStep},
			gate_fixture.Integrating(gate_fixture.GoVariables(), base, candidate), gate_fixture.Given{Tools: tools})
		if run.ExitCode != 1 || len(run.Findings) != 1 || run.Findings[0].Place() != thingPath+":5 Build" {
			test.Errorf("verify exited %d with findings %v, want 1 and one at %s:5\n%s", run.ExitCode,
				gate_fixture.Places(run.Findings), thingPath, run.Said())
		}
	})
}
