package unit_key

import (
	"strings"
	"sync"
)

// The commands a Keyer asks go for its modules, as a canned runner is keyed by them. The work edit's command is
// followed by the go.work's path.
const (
	modulesTestFlagsCommand     = "go env GOFLAGS"
	modulesTestSelectionCommand = "go list -mod=readonly -m -json all"
	modulesTestWorkEditCommand  = "go work edit -json "
)

// A modulesTestRunner is the go a Keyer asks about its modules, canned: it answers go env `GOFLAGS` and the selection
// as given, the go work edit of each path a test names, and refuses any other command. It records every command it was
// asked, so a test counts the runs.
type modulesTestRunner struct {
	mutex    sync.Mutex
	canned   *cannedRunner
	commands []string
}

// newModulesTestRunner is a runner whose go selects each module at the version selected names and whose `GOFLAGS` is
// goFlags.
func newModulesTestRunner(selected modulesTestVersions, goFlags string) *modulesTestRunner {
	return &modulesTestRunner{canned: &cannedRunner{
		answers: map[string]string{
			modulesTestFlagsCommand:     goFlags + "\n",
			modulesTestSelectionCommand: modulesTestSelection(selected),
		},
		failures: map[string]error{},
	}}
}

// modulesTestSelection is what `go list -mod=readonly -m -json all` prints when go selects each module at the version
// versions names: one JSON object each, the tree's own module first.
func modulesTestSelection(versions modulesTestVersions) string {
	return `{"Path":"` + modulesTestRoot + `","Main":true}` + "\n" +
		`{"Path":"` + modulesTestCompilerDependency + `","Version":"` + versions.compilerDependency + `"}` + "\n" +
		`{"Path":"` + modulesTestDependency + `","Version":"` + versions.dependency + `"}` + "\n" +
		`{"Path":"` + modulesTestUnused + `","Version":"` + versions.unused + `"}` + "\n"
}

func (runner *modulesTestRunner) run(directory string, name string, arguments ...string) ([]byte, error) {
	runner.mutex.Lock()
	defer runner.mutex.Unlock()
	runner.commands = append(runner.commands, name+" "+strings.Join(arguments, " "))
	return runner.canned.run(directory, name, arguments...)
}

// asked is how many times the runner was asked command.
func (runner *modulesTestRunner) asked(command string) int {
	runner.mutex.Lock()
	defer runner.mutex.Unlock()
	count := 0
	for _, each := range runner.commands {
		if each == command {
			count++
		}
	}
	return count
}
