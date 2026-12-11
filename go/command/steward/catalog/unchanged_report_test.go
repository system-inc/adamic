package catalog

import (
	"testing"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// CatalogCheck as the line runs it, over a change that leaves check.sh unparseable, says what it said before the
// steps ran their tools as the thing under test: its report is held to the one it wrote then (#rn5cz2q).
func TestCatalogCheckReportsAsItDidWithNoCandidate(test *testing.T) {
	test.Parallel()
	made, base := scriptBase(test)
	candidate := made.Commit(map[string]string{checkScriptPath: brokenScript})
	run := made.Verify([]steward.Step{checkScriptStep, passes}, gate_fixture.AsTheLineRuns(nil, base))
	if run.ExitCode != 1 {
		test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
	}
	gate_fixture.HoldsReport(test, run, CheckScriptName, base, candidate)
}

// CatalogApply as the line runs it, over a change that stales an undo patch, says what it said before the steps ran
// their tools as the thing under test: its report is held to the one it wrote then (#rn5cz2q).
func TestCatalogApplyReportsAsItDidWithNoCandidate(test *testing.T) {
	test.Parallel()
	made, base := catalogBase(test)
	candidate := made.Commit(map[string]string{
		thingPath: thingWith(map[int]string{2: "line three, fixed another way"}),
	})
	run := made.Verify([]steward.Step{applyStep, passes}, gate_fixture.AsTheLineRuns(nil, base))
	if run.ExitCode != 1 {
		test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
	}
	gate_fixture.HoldsReport(test, run, ApplyName, base, candidate)
}
