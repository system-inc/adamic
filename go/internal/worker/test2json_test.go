package worker

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// Every mutant check execs the one test2json built for the package's run, never `go tool test2json`, so no check
// execs a file another check's go is still writing into its cache. The race itself can't be made to happen on demand,
// so this pins what removes it: the file is there to exec, whatever Go build cache the run reads through, and two
// checks' commands, for two mutants, run it, handed test2json's own arguments. Mutants: each check asks
// `go tool test2json` again (the commands run go); test2json named by `go tool -n test2json`, which under a runner's
// `GOCACHEPROG` names a file go removed as it exited (not there).
func TestWorkerMutantChecksExecOneResolvedTest2json(test *testing.T) {
	test.Parallel()
	resolved, buildError := test2json()
	if buildError != nil {
		test.Fatalf("test2json: %v", buildError)
	}
	if filepath.Base(resolved) != "test2json" || !filepath.IsAbs(resolved) {
		test.Fatalf("test2json is at %q, want test2json's whole path", resolved)
	}
	info, statError := os.Stat(resolved)
	if statError != nil {
		test.Fatalf("test2json isn't there to exec: %v", statError)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o100 == 0 {
		test.Fatalf("test2json at %s is %s, not a file to exec", resolved, info.Mode())
	}
	for _, mutant := range []string{"", "swallow-handler-bug"} {
		command := mutantCheckCommand(test, filepath.Join(test.TempDir(), "worker.test"), "TestWorkerModules", mutant)
		if command.Path != resolved || len(command.Args) < 2 || command.Args[1] != "-t" ||
			slices.Contains(command.Args, "tool") {
			test.Errorf("the check for %q runs %s %q, want %s with test2json's own arguments", mutant, command.Path,
				command.Args[1:], resolved)
		}
	}
}
