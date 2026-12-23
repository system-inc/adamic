package native

import (
	"errors"
	"os"
	"os/exec"
	"testing"

	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// runToExit runs name, with environment added to the test's own, until it exits, and returns what it wrote to each
// stream and how it ended: nil for exit 0, an *exec.ExitError for any other. The run has no limit of its own, since a
// machine running every package at once can take any number of seconds to start a program, and nothing here measures
// that. A program that never ends is killed at the test's teardown, and that is red, as is one that can't start.
func runToExit(
	test *testing.T,
	environment []string,
	name string,
	arguments ...string,
) (stdout, stderr []byte, runError error) {
	test.Helper()
	teardownContext := test_deadline.Context(test)
	command := exec.CommandContext(teardownContext, name, arguments...)
	command.Env = append(os.Environ(), environment...)
	stdout, stderr, runError = child_guard.Capture(teardownContext, command)
	var exited *exec.ExitError
	if teardownContext.Err() != nil || runError != nil && !errors.As(runError, &exited) {
		test.Fatalf("%s didn't run to its exit: %v\nstdout: %s\nstderr: %s", name, runError, stdout, stderr)
	}
	return stdout, stderr, runError
}

// exitStatus is the status a run that returned runError exited with: 0 for none, and -1 for one a signal ended.
func exitStatus(runError error) int {
	var exited *exec.ExitError
	if errors.As(runError, &exited) {
		return exited.ExitCode()
	}
	return 0
}
