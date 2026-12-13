package worker

import (
	"path/filepath"
	"slices"
	"testing"
)

// Every mutant check execs the one test2json resolved for the package's run, never `go tool test2json`, so no check
// execs a file another check's go is still writing into its cache. The race itself can't be made to happen on demand,
// so this pins what removes it: two checks' commands, for two mutants, run the same resolved file, handed test2json's
// own arguments. Mutant: each check asks `go tool test2json` again (the commands run go).
func TestWorkerMutantChecksExecOneResolvedTest2json(test *testing.T) {
	test.Parallel()
	resolved, resolveError := test2json()
	if resolveError != nil {
		test.Fatalf("go tool -n test2json: %v", resolveError)
	}
	if filepath.Base(resolved) != "test2json" || !filepath.IsAbs(resolved) {
		test.Fatalf("go tool -n test2json named %q, want test2json's whole path", resolved)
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
