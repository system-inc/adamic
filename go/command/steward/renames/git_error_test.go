package renames

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// assumedOtherOwner is git's own seam for its ownership check: set, git treats every repository as another account's,
// as a job's account meets the history Loom's runner lays root's, so a test box whose account owns every repository it
// makes can show the refusal.
const assumedOtherOwner = "GIT_TEST_ASSUME_DIFFERENT_OWNER=1"

// Git refuses a repository another account owns unless safe.directory names it, and a CommandGit run names its
// directory so: a checkout and a bare repository, as Loom lays a history, are each read through it with git told
// every repository is another account's, where the same read without the name is refused as of dubious ownership,
// which holds the seam to what it stands for. Mutant: the name left off CommandGit's run (both reads are refused).
func TestCommandGitReadsARepositoryAnotherAccountOwns(test *testing.T) {
	test.Parallel()
	made := func(directory string, arguments ...string) {
		test.Helper()
		command := toolchain.GitCommandIn(directory, arguments...)
		command.Env = append(command.Env, "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.invalid",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.invalid")
		if output, runError := command.CombinedOutput(); runError != nil {
			test.Fatalf("git %s: %v\n%s", strings.Join(arguments, " "), runError, output)
		}
	}
	checkout := test.TempDir()
	made(checkout, "init", "--quiet")
	if writeError := os.WriteFile(filepath.Join(checkout, "README.md"), []byte("history\n"), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	made(checkout, "add", "README.md")
	made(checkout, "commit", "--quiet", "--message", "history")
	history := filepath.Join(test.TempDir(), "adamic.git")
	made(checkout, "clone", "--quiet", "--bare", checkout, history)
	environment := toolchain.GitEnvironment(assumedOtherOwner)
	for _, repository := range []string{checkout, history} {
		unnamed := exec.Command("git", "-C", repository, "rev-parse", "--verify", "HEAD^{commit}")
		unnamed.Env = environment
		if output, unnamedError := unnamed.CombinedOutput(); unnamedError == nil ||
			!strings.Contains(string(output), "dubious ownership") {
			test.Fatalf("git read %s with no safe.directory and %s (%v: %s), want it refused as of dubious "+
				"ownership, or the seam doesn't stand for another account's repository", repository, assumedOtherOwner,
				unnamedError, output)
		}
		if head, readError := CommandGit(repository, environment)(nil, "rev-parse", "--verify",
			"HEAD^{commit}"); readError != nil || len(strings.TrimSpace(string(head))) != 40 {
			test.Errorf("CommandGit read %s, another account's, as %q (%v), want its commit", repository, head,
				readError)
		}
	}
}
