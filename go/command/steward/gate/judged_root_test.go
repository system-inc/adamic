package gate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// With a change commit named, the tree a step judges is the change's, never the checkout, which a runner lays with
// only what the steward's build reads: a file the change adds is in the judged tree and read by a tool run inside it,
// while the checkout still stands at the base. With none named, the judged tree is the checkout. Mutant: JudgedRoot
// answers the working directory, and the change's file is read nowhere, exit 1.
func TestAStepJudgesTheChangesTreeNeverTheCheckout(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(map[string]string{"notes.txt": "notes\n"})
	candidate := made.Commit(map[string]string{"change.txt": "the change\n"})
	made.Git("checkout", "--quiet", base)
	reads := steward.Step{Name: "Reads", Phase: report.PhaseCheck, Run: func(stepContext *steward.Context) error {
		return InJudgedTree(stepContext, func(root string) error {
			content, readError := os.ReadFile(filepath.Join(root, "change.txt"))
			if readError != nil {
				return readError
			}
			var printed strings.Builder
			if _, runError := stepContext.RunTool(steward.Tool{
				Name:           "cat",
				Arguments:      []string{"change.txt"},
				StandardOutput: &printed,
			}); runError != nil {
				return runError
			}
			if printed.String() != string(content) || string(content) != "the change\n" {
				return stepContext.Fail(report.Failure{Message: "read " + string(content) + " and " + printed.String()})
			}
			return nil
		})
	}}
	run := made.Verify([]steward.Step{reads}, gate_fixture.Integrating(nil, base, candidate))
	if run.ExitCode != 0 {
		test.Errorf("with the change named, verify exited %d, want 0\n%s", run.ExitCode, run.Said())
	}
	made.Git("checkout", "--quiet", candidate)
	local := made.Verify([]steward.Step{reads}, nil)
	if local.ExitCode != 0 {
		test.Errorf("on the checkout itself, verify exited %d, want 0\n%s", local.ExitCode, local.Said())
	}
}
