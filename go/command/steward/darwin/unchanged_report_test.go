package darwin

import (
	"encoding/json"
	"testing"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// DarwinVet as the line runs it, over a darwin-only test calling a function nothing declares, says what it said before
// its tools ran as the thing under test: its report is held to the one it wrote then (#rn5cz2q).
func TestDarwinVetReportsAsItDidWithNoCandidate(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := darwinTree(test, map[string]string{witnessPath: undefinedCall("apple")})
		head := made.Git("rev-parse", "HEAD")
		run := made.VerifyGiven([]steward.Step{vetStep}, gate_fixture.AsTheLineRuns(gate_fixture.GoVariables(), head),
			gate_fixture.Given{Tools: tools})
		if run.ExitCode != 1 {
			test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
		}
		gate_fixture.HoldsReport(test, run, VetName, head)
	})
}

// Darwin as the line runs it, over a change to a darwin path whose record says its tests failed, says what it said
// before its tools ran as the thing under test: its report is held to the one it wrote then (#rn5cz2q).
func TestDarwinReportsAsItDidWithNoCandidate(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made, base := recordsBase(test, nil)
		candidate := made.Commit(appleEdit)
		records := test.TempDir()
		given := gate_fixture.Given{
			Tools:     tools,
			Flags:     []steward.Flag{RecordsFlag},
			Arguments: []string{"--" + RecordsFlag.Name, records},
		}
		variables := gate_fixture.AsTheLineRuns(gate_fixture.GoVariables(), base)
		digest := digestOf(test, made.VerifyGiven([]steward.Step{darwinStep, passes}, variables, given))
		failed := greenRecord(tipOf("c"), digest)
		failed["counts"] = json.RawMessage(`{"passed": 11, "failed": 1, "skipped": 1}`)
		writeRecord(test, records, failed)
		run := made.VerifyGiven([]steward.Step{darwinStep, passes}, variables, given)
		if run.ExitCode != 1 {
			test.Fatalf("verify exited %d over a failed record, want 1\n%s", run.ExitCode, run.Said())
		}
		gate_fixture.HoldsReport(test, run, DarwinName, base, candidate)
	})
}
