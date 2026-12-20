package gate

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
	"github.com/system-inc/adamic/go/tests/helpers/tracked"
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

// The change's copy holds no `.git`, and its tracked files are still the change's own, from the library's listing of
// the copy: a file the change adds is listed, one it removes isn't, a submodule the copy's .gitmodules names is its
// one gitlink entry with none of its files, and the checkout, standing at the base, is never what answers. Mutant:
// JudgedRoot lists nothing, and tracked.Files refuses the copy as having no .git and no manifest, exit 2.
func TestTheChangesTrackedFilesAreTheLibrarysListing(test *testing.T) {
	test.Parallel()
	inner := gate_fixture.NewRepository(test)
	inner.Commit(map[string]string{"inner.txt": "inner\n", "deeper/more.txt": "more\n"})
	made := gate_fixture.NewRepository(test)
	base := made.Commit(map[string]string{"notes.txt": "notes\n", "old.txt": "old\n"})
	made.Git("-c", "protocol.file.allow=always", "submodule", "add", "--quiet", inner.Root, "lib")
	candidate := made.Commit(map[string]string{"change.txt": "the change\n"}, "old.txt")
	made.Git("checkout", "--quiet", base)
	lists := steward.Step{Name: "Lists", Phase: report.PhaseCheck, Run: func(stepContext *steward.Context) error {
		root, rootError := JudgedRoot(stepContext)
		if rootError != nil {
			return rootError
		}
		if tracked.Git(root) {
			return stepContext.Fail(report.Failure{Message: "the change's copy holds a .git"})
		}
		entries, filesError := tracked.Files(root)
		if filesError != nil {
			return filesError
		}
		var listed []string
		for _, entry := range entries {
			if entry.Submodule() {
				listed = append(listed, entry.Path+" (gitlink)")
				continue
			}
			listed = append(listed, entry.Path)
		}
		want := []string{".gitmodules", "change.txt", "lib (gitlink)", "notes.txt"}
		if !slices.Equal(listed, want) {
			return stepContext.Fail(report.Failure{
				Message: fmt.Sprintf("the copy's tracked files are %q, want %q", listed, want),
			})
		}
		return nil
	}}
	run := made.Verify([]steward.Step{lists}, gate_fixture.Integrating(nil, base, candidate))
	if run.ExitCode != 0 {
		test.Errorf("verify exited %d, want 0\n%s", run.ExitCode, run.Said())
	}
}
