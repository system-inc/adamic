package gate

import (
	"testing"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// A policy of PolicyFolder is read at a base from before the layout move where that base holds it, FormerPolicyFolder,
// and at a base from after the move at its home, which wins where a base holds both; a base holding neither holds no
// policy. Mutant: BasePolicyPaths answers policyPath alone, and the former folder's policy is never read, exit 0.
func TestReadPolicyReadsABaseFromBeforeTheLayoutMoveAtTheFormerFolder(test *testing.T) {
	test.Parallel()
	homePath := PolicyFolder + "forbidden.json"
	formerPath := FormerPolicyFolder + "forbidden.json"
	forbids := "{\"forbidden\": [\"secret.txt\"]}\n"
	allows := "{\"forbidden\": []}\n"
	for _, example := range []struct {
		name         string
		basePolicy   map[string]string
		wantExitCode int
	}{
		{
			name:         "the base holds it at the former folder",
			basePolicy:   map[string]string{formerPath: forbids},
			wantExitCode: 1,
		},
		{name: "the base holds it at its home", basePolicy: map[string]string{homePath: forbids}, wantExitCode: 1},
		{
			name:         "the base holds both, and its home wins",
			basePolicy:   map[string]string{homePath: allows, formerPath: forbids},
			wantExitCode: 0,
		},
		{
			name:         "the base holds neither",
			basePolicy:   map[string]string{"unrelated.txt": "unrelated\n"},
			wantExitCode: 0,
		},
	} {
		made := gate_fixture.NewRepository(test)
		base := made.Commit(example.basePolicy)
		candidate := made.Commit(map[string]string{"secret.txt": "secret\n"})
		run := made.Verify([]steward.Step{forbiddenStepAt(homePath)}, map[string]string{
			steward.VariableBase:      base,
			steward.VariableCandidate: candidate,
		})
		if run.ExitCode != example.wantExitCode {
			test.Errorf(
				"%s: verify exited %d, want %d\n%s",
				example.name,
				run.ExitCode,
				example.wantExitCode,
				run.Said(),
			)
		}
	}
}
