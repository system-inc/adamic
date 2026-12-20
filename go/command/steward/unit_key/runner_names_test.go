package unit_key

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/closure"
)

// A runnerNamesRecorder records the program name of every command a Keyer asks of its Runner. It hands go and git to
// next, the Runner it wraps, and refuses any other name without running it, so a call that asks for another program
// is named by the test that reads the names, never run.
type runnerNamesRecorder struct {
	next  Runner
	mutex sync.Mutex
	names []string
}

func (recorder *runnerNamesRecorder) run(directory string, name string, arguments ...string) ([]byte, error) {
	recorder.mutex.Lock()
	recorder.names = append(recorder.names, name)
	recorder.mutex.Unlock()
	if name != "go" && name != "git" {
		return nil, fmt.Errorf("the recording runner runs go and git alone, and was asked for %s %s", name,
			strings.Join(arguments, " "))
	}
	return recorder.next(directory, name, arguments...)
}

// The build floor's baseline rules whole_suite's goInImage.run, which hands every name but go to closure.RunCommand,
// as running git alone, since git is the one other program unit_key asks its Runner for. A Runner call that asks for
// any other program would run through that same call unread, so this holds the ruling: a full Open and Key of the
// fixture asks its Runner for go and git and nothing else.
func TestAUnitKeyAsksItsRunnerForGoAndGitAlone(test *testing.T) {
	test.Parallel()
	recorder := &runnerNamesRecorder{next: closure.RunCommand}
	keyer, openError := Open(wholeKeyRepository(test).Root, recorder.run, Policy{})
	var keyErrors []error
	keyed := 0
	if openError == nil {
		for _, importPath := range keyer.Packages() {
			if _, keyError := keyer.Key(wholeKeyShared(), Unit{Package: importPath}); keyError != nil {
				keyErrors = append(keyErrors, keyError)
				continue
			}
			keyed++
		}
	}
	// The names are read before an error stops the test, so a call that asks for another program is named even when
	// its refusal fails the open.
	recorder.mutex.Lock()
	asked := slices.Compact(slices.Sorted(slices.Values(recorder.names)))
	recorder.mutex.Unlock()
	readsExpectList(test, "the programs unit_key asked its Runner for", asked, []string{"git", "go"})
	if openError != nil {
		test.Fatal(openError)
	}
	for _, keyError := range keyErrors {
		test.Error(keyError)
	}
	if keyed != len(wholeKeyPackages) {
		test.Errorf("the fixture keyed %d units, want %d", keyed, len(wholeKeyPackages))
	}
}
