package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/child_guard"
)

// Bound every child without an external timeout tool. A shorter parent shard
// deadline still wins. Killing the group also stops Go's compiler descendants.
// The command's context comes with it, for inventoryEngineOutput to end the reads by.
func inventoryEngineCommand(
	parent context.Context,
	name string,
	arguments ...string,
) (*exec.Cmd, context.Context, context.CancelFunc) {
	timeoutContext, cancel := context.WithTimeout(parent, 90*time.Second)
	command := exec.CommandContext(timeoutContext, name, arguments...)
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error {
		if command.Process == nil {
			return os.ErrProcessDone
		}
		killError := syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
		if errors.Is(killError, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return killError
	}
	return command, timeoutContext, cancel
}

// Cancel before go test itself exits, leaving a second for the group's kill and
// the reads to end. This prevents a killed test process from abandoning a
// compiler's separate group.
func inventoryEngineTestCommand(
	test *testing.T,
	name string,
	arguments ...string,
) (*exec.Cmd, context.Context, context.CancelFunc) {
	test.Helper()
	parent := context.Background()
	cancelParent := func() {
		// Without a test deadline, the parent is the background context, which has nothing to cancel.
	}
	if deadline, ok := test.Deadline(); ok {
		parent, cancelParent = context.WithDeadline(parent, deadline.Add(-time.Second))
	}
	command, commandContext, cancel := inventoryEngineCommand(parent, name, arguments...)
	return command, commandContext, func() { cancel(); cancelParent() }
}

// inventoryEngineOutput reads a case's output through child_guard.Capture, to its end with no timer deciding when:
// exec's own copying under a one-second WaitDelay reported exec.ErrWaitDelay whenever the reads hadn't reached EOF a
// second after the case exited, so a case that had finished could fail its shard under load (#n3gk22h's shape).
// callerContext, the command's own deadline, still ends a hung case, and the deadlines above are unchanged. It returns
// stdout, then stderr; the callers log the output or look for a line anywhere in it.
func inventoryEngineOutput(callerContext context.Context, command *exec.Cmd) ([]byte, error) {
	stdout, stderr, captureError := child_guard.Capture(callerContext, command)
	return append(stdout, stderr...), captureError
}
