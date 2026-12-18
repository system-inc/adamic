package catalog

import (
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// Each test builds a tiny catalog in a repository of its own (gate_fixture): one source file and one undo patch
// that edits its third line, and a change on it.

// thingPath is the source file the fixture's undo patch edits.
const thingPath = "code/thing.c"

// thingLines are the source file's lines, twelve so a change at its end leaves the patch's context alone.
var thingLines = []string{
	"line one", "line two", "line three", "line four", "line five", "line six",
	"line seven", "line eight", "line nine", "line ten", "line eleven", "line twelve",
}

// thingWith is the source file with each line replaced by its index, counting from 0.
func thingWith(replaced map[int]string) string {
	lines := slices.Clone(thingLines)
	for index, line := range replaced {
		lines[index] = line
	}
	return strings.Join(lines, "\n") + "\n"
}

// undoPatchPath is the fixture's undo patch, entry 03.
const undoPatchPath = "go/command/steward/catalog/bugs/03-undo-thing.patch"

// undoPatchContent puts the bug back on the third line. Its +++ b/ line is its line 2.
const undoPatchContent = "--- a/code/thing.c\n" +
	"+++ b/code/thing.c\n" +
	"@@ -2,3 +2,3 @@\n" +
	" line two\n" +
	"-line three\n" +
	"+line three, undone\n" +
	" line four\n"

// catalogBase is a base whose undo patch applies to it, with an unrelated file beside them.
func catalogBase(test *testing.T) (gate_fixture.Repository, string) {
	test.Helper()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(map[string]string{
		thingPath:          strings.Join(thingLines, "\n") + "\n",
		undoPatchPath:      undoPatchContent,
		"documentation.md": "words\n",
	})
	return made, base
}

// passes is a step after CatalogApply that judges and passes, so a run whose CatalogApply skipped still judged
// something and ends Passed, as verify's other steps do.
var passes = steward.Step{Name: "Passes", Phase: report.PhaseCheck, Run: func(*steward.Context) error { return nil }}

// applyStep is CatalogApply as verify holds it.
var applyStep = steward.Step{Name: ApplyName, Phase: report.PhaseTest, Run: Apply, Description: ApplyDescription}

// verifyApply runs CatalogApply, then passes, over the change from base to candidate.
func verifyApply(made gate_fixture.Repository, base string, candidate string) gate_fixture.Verified {
	return made.Verify([]steward.Step{applyStep, passes}, map[string]string{
		steward.VariableBaseCommit:   base,
		steward.VariableChangeCommit: candidate,
	})
}

// endedOf is how the named step ended in run, "" when it didn't.
func endedOf(run gate_fixture.Verified, name string) string {
	for _, ended := range run.StepsEnded {
		if ended.Name == name {
			return ended.Ended()
		}
	}
	return ""
}

// A change that edits the exact lines an undo patch edits stales it: the patch applied at the base and doesn't at
// the candidate, so the step fails with one finding on the patch's +++ b/ line naming the target and the entry to
// refresh. Mutant: the candidate's index read from the base, and the staled patch applies on both sides and passes.
func TestAChangeEditingAnUndoPatchsLinesFailsNamingThePatch(test *testing.T) {
	test.Parallel()
	made, base := catalogBase(test)
	candidate := made.Commit(map[string]string{
		thingPath: thingWith(map[int]string{2: "line three, fixed another way"}),
	})
	run := verifyApply(made, base, candidate)
	if run.ExitCode != 1 {
		test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
	}
	if got, want := gate_fixture.Places(run.Findings), []string{undoPatchPath + ":2 CatalogPatchStaled"}; !slices.Equal(
		got,
		want,
	) {
		test.Fatalf("the findings are %v, want %v\n%s", got, want, run.Said())
	}
	for _, words := range []string{"changes " + thingPath, "--entry 03", "refresh the patch in this landing"} {
		if !strings.Contains(run.Findings[0].Message, words) {
			test.Errorf("the finding says %q, want it to say %q", run.Findings[0].Message, words)
		}
	}
	if len(run.Failures) != 1 || !strings.HasPrefix(run.Failures[0].Message, "1 undo patch of the bug catalog no "+
		"longer applies with this change") {
		test.Errorf("the failures are %v, want one naming the staled patch\n%s", run.Failures, run.Said())
	}
	if !strings.Contains(run.StandardOutput, "1 undo patches the change touches, 1 staled by it") {
		test.Errorf("the step's output doesn't count the staled patch\n%s", run.Said())
	}
}

// A patch already stale at the base, whose target the change touches elsewhere, is a note on the patch's line and
// fails nothing: the change didn't stale it.
func TestAPatchStaleAtTheBaseIsANoteAndPasses(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(map[string]string{
		thingPath:     thingWith(map[int]string{2: "line three, moved on before this change"}),
		undoPatchPath: undoPatchContent,
	})
	candidate := made.Commit(map[string]string{thingPath: thingWith(map[int]string{
		2:  "line three, moved on before this change",
		10: "line eleven, edited",
	})})
	run := verifyApply(made, base, candidate)
	if run.ExitCode != 0 || len(run.Failures) != 0 {
		test.Fatalf("verify exited %d with failures, want 0 and none\n%s", run.ExitCode, run.Said())
	}
	if got, want := gate_fixture.Places(run.Findings), []string{
		undoPatchPath + ":2 CatalogPatchAlreadyStale",
	}; !slices.Equal(got, want) {
		test.Errorf("the findings are %v, want %v\n%s", got, want, run.Said())
	}
	if got := endedOf(run, ApplyName); got != ApplyName+" Passed" {
		test.Errorf("the step ended %q, want it Passed\n%s", got, run.Said())
	}
}

// A change that touches a patch's target away from the lines it edits leaves the patch applying, and passes with no
// finding.
func TestAChangeTheUndoPatchStillAppliesOverPasses(test *testing.T) {
	test.Parallel()
	made, base := catalogBase(test)
	candidate := made.Commit(map[string]string{thingPath: thingWith(map[int]string{10: "line eleven, edited"})})
	run := verifyApply(made, base, candidate)
	if run.ExitCode != 0 || len(run.Findings) != 0 || len(run.Failures) != 0 {
		test.Errorf("verify exited %d with findings or failures, want 0 and none\n%s", run.ExitCode, run.Said())
	}
	if got := endedOf(run, ApplyName); got != ApplyName+" Passed" {
		test.Errorf("the step ended %q, want it Passed\n%s", got, run.Said())
	}
}

// A change that touches no patch's target gives the step no work, so it ends Skipped saying so, as it does with no
// base, and the command goes on.
func TestAChangeTouchingNoPatchTargetIsSkipped(test *testing.T) {
	test.Parallel()
	made, base := catalogBase(test)
	candidate := made.Commit(map[string]string{"documentation.md": "more words\n"})
	for _, example := range []struct {
		name      string
		variables map[string]string
		want      string
	}{
		{
			name:      "no target touched",
			variables: map[string]string{steward.VariableBaseCommit: base, steward.VariableChangeCommit: candidate},
			want:      ApplyName + " Skipped no catalog patch target in this change",
		},
		{
			name:      "no base",
			variables: map[string]string{steward.VariableChangeCommit: candidate},
			want: ApplyName + " Skipped " + steward.VariableBaseCommit +
				" is unset, so there is no change to read",
		},
	} {
		run := made.Verify([]steward.Step{applyStep, passes}, example.variables)
		if run.ExitCode != 0 || len(run.Findings) != 0 || len(run.Failures) != 0 {
			test.Errorf("%s: verify exited %d with findings or failures, want 0 and none\n%s", example.name,
				run.ExitCode, run.Said())
		}
		if got := endedOf(run, ApplyName); got != example.want {
			test.Errorf("%s: the step ended %q, want %q", example.name, got, example.want)
		}
	}
}

// A base the history doesn't hold is the runner's to fix, so the step refuses, judging nothing, and never fails the
// change.
func TestABaseTheHistoryLacksIsRefused(test *testing.T) {
	test.Parallel()
	made, _ := catalogBase(test)
	candidate := made.Commit(map[string]string{
		thingPath: thingWith(map[int]string{2: "line three, fixed another way"}),
	})
	run := verifyApply(made, strings.Repeat("0", 40), candidate)
	if run.ExitCode != 2 {
		test.Errorf("verify exited %d, want 2\n%s", run.ExitCode, run.Said())
	}
}

// An undo patch's entry is the digits its name opens with, as check.sh's --entry takes it.
func TestEntryNumberIsThePatchNamesDigits(test *testing.T) {
	test.Parallel()
	for patchPath, want := range map[string]string{
		"go/command/steward/catalog/bugs/03-undo-thing.patch": "03",
		"go/command/steward/catalog/bugs/12-refuse.patch":     "12",
		"go/command/steward/catalog/bugs/unnumbered.patch":    "NN",
	} {
		if got := entryNumber(patchPath); got != want {
			test.Errorf("entryNumber(%q) = %q, want %q", patchPath, got, want)
		}
	}
}
