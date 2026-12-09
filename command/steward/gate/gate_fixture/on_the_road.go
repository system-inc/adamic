package gate_fixture

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/system-inc/steward-go/source/steward"
)

// OnTheRoad is a copy of variables with the runner's variables as Loom's integrate kind hands a step (#rn5cz2q): the
// change's base, the candidate named, and the steward built from the base, so the step's tools under test run in the
// run's work tree and it reads the tree it judges there (gate.JudgedRoot). The library makes that tree with git, and
// the step asks git of it, so git's configuration is held out of reach as toolchain holds it (GitVariables).
func OnTheRoad(variables map[string]string, base string, candidate string) map[string]string {
	road := maps.Clone(variables)
	if road == nil {
		road = map[string]string{}
	}
	for name, value := range GitVariables() {
		if strings.HasPrefix(name, "GIT_") || name == "LC_ALL" {
			road[name] = value
		}
	}
	road[steward.VariableBase] = base
	road[steward.VariableCandidate] = candidate
	road[steward.VariableBuiltFrom] = string(steward.BuiltFromBase)
	return road
}

// movedContent is what MovingTree writes over the file it moves.
const movedContent = "moved by a tool under test\n"

// MovingTree is tools with one tracked file of the work tree rewritten once the first run after names has run, as a
// tool under test that writes where it runs would leave it: path, relative to the top of the tree the run ran in (the
// nearest directory above it holding .git), removed and written again with other bytes, since the work tree's files
// are read-only and its directories writable. It stands between a step's tool and the step's read of the tree, so a
// test can show the step fails rather than judge what it would read of a moved tree.
func MovingTree(
	tools steward.ToolRunner,
	after func(command steward.ToolCommand) bool,
	path string,
) steward.ToolRunner {
	var once sync.Once
	return steward.ToolRunner{
		Find: tools.Find,
		Run: func(cancel context.Context, command steward.ToolCommand) (steward.ToolExit, error) {
			exit, runError := tools.Run(cancel, command)
			if runError != nil || !after(command) {
				return exit, runError
			}
			// The run's output is read through before the tree moves, so the step sees the run whole and only then a
			// tree that isn't the one the run read.
			if exit.OutputEnded != nil {
				<-exit.OutputEnded
			}
			var moveError error
			once.Do(func() { moveError = moveTrackedFile(command.Directory, path) })
			if moveError != nil {
				return exit, moveError
			}
			return exit, nil
		},
	}
}

// moveTrackedFile rewrites path in the tree whose top is the nearest directory at or above directory holding .git.
func moveTrackedFile(directory string, path string) error {
	top := directory
	for {
		if _, statError := os.Lstat(filepath.Join(top, ".git")); statError == nil {
			break
		} else if !errors.Is(statError, fs.ErrNotExist) {
			return statError
		}
		parent := filepath.Dir(top)
		if parent == top {
			return errors.New("no directory at or above " + directory + " holds .git, so there is no tree to move")
		}
		top = parent
	}
	file := filepath.Join(top, filepath.FromSlash(path))
	if removeError := os.Remove(file); removeError != nil {
		return removeError
	}
	return os.WriteFile(file, []byte(movedContent), 0o644)
}

// Ran is whether a command runs program, by its name, with first as its first argument: a go build, a git rev-parse.
func Ran(program string, first string) func(command steward.ToolCommand) bool {
	return func(command steward.ToolCommand) bool {
		return filepath.Base(command.Path) == program && len(command.Arguments) > 0 && command.Arguments[0] == first
	}
}

// FailedTreeMoved fails the test unless run failed, exit 1, with exactly one finding, the TreeMoved one at path, the
// file the test's tool moved: the step judged nothing of the moved tree, and named what moved as the change's red.
func FailedTreeMoved(test *testing.T, run Verified, path string) {
	test.Helper()
	want := path + " TreeMoved"
	if run.ExitCode != 1 || len(run.Findings) != 1 || run.Findings[0].Place() != want {
		test.Errorf("verify exited %d with findings %v, want 1 and only %s, since a tool moved the tree it judges\n%s",
			run.ExitCode, Places(run.Findings), want, run.Said())
	}
}
