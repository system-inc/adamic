package safe_directory

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// assumedOtherOwner is git's own seam for its ownership check: set, git treats every repository as another account's,
// as a job's account meets the history Loom's runner lays root's, so a test box whose account owns every repository it
// makes can show the refusal.
const assumedOtherOwner = "GIT_TEST_ASSUME_DIFFERENT_OWNER=1"

// sealedGit is an environment for git that reads no configuration of the machine's, no global file and no system one,
// so only what a test names reaches it, with more laid after it. It isn't toolchain.GitEnvironment, whose own
// GIT_CONFIG_COUNT pairs the variables under test would replace.
func sealedGit(more ...string) []string {
	return append([]string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"LC_ALL=C"}, more...)
}

// A child process handed Variables reads a repository another account owns: a bare repository, as Loom lays a
// history, reached through a link, is read by a git told every repository is another account's once Variables name
// it, where the same read without them is refused as of dubious ownership, which holds the seam to what it stands
// for. Mutants: the variables' value left unresolved, and the read through the link is refused; the count left out,
// and both are.
func TestVariablesNameARepositoryAnotherAccountOwnsSafe(test *testing.T) {
	test.Parallel()
	checkout := test.TempDir()
	made := func(arguments ...string) {
		test.Helper()
		command := exec.Command("git", arguments...)
		command.Dir = checkout
		command.Env = sealedGit("GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.invalid",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.invalid")
		if output, runError := command.CombinedOutput(); runError != nil {
			test.Fatalf("git %s: %v\n%s", strings.Join(arguments, " "), runError, output)
		}
	}
	made("init", "--quiet")
	if writeError := os.WriteFile(filepath.Join(checkout, "README.md"), []byte("history\n"), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	made("add", "README.md")
	made("commit", "--quiet", "--message", "history")
	scratch := test.TempDir()
	history := filepath.Join(scratch, "adamic.git")
	made("clone", "--quiet", "--bare", checkout, history)
	linked := filepath.Join(scratch, "linked.git")
	if linkError := os.Symlink(history, linked); linkError != nil {
		test.Fatal(linkError)
	}
	for _, repository := range []string{history, linked} {
		unnamed := exec.Command("git", "-C", repository, "rev-parse", "--verify", "HEAD^{commit}")
		unnamed.Env = sealedGit(assumedOtherOwner)
		if output, unnamedError := unnamed.CombinedOutput(); unnamedError == nil ||
			!strings.Contains(string(output), "dubious ownership") {
			test.Fatalf("git read %s with no safe.directory and %s (%v: %s), want it refused as of dubious "+
				"ownership, or the seam doesn't stand for another account's repository", repository, assumedOtherOwner,
				unnamedError, output)
		}
		named := exec.Command("git", "-C", repository, "rev-parse", "--verify", "HEAD^{commit}")
		named.Env = sealedGit(assumedOtherOwner)
		for name, value := range Variables(repository) {
			named.Env = append(named.Env, name+"="+value)
		}
		if output, namedError := named.CombinedOutput(); namedError != nil ||
			len(strings.TrimSpace(string(output))) != 40 {
			test.Errorf("git read %s, another account's, with Variables as %q (%v), want its commit", repository,
				output, namedError)
		}
	}
}
