package css_numbers

import (
	"context"
	"errors"
	"github.com/system-inc/adamic/internal/child_guard"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// numbersCommand bounds each owned child, including its compiler descendants. It returns the command's context with it,
// for child_guard.Capture to end the reads by.
func numbersCommand(test *testing.T, name string, arguments ...string) (*exec.Cmd, context.Context) {
	test.Helper()
	timeoutContext, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	return numbersCommandContext(test, timeoutContext, cancel, name, arguments...), timeoutContext
}

// Shared setup has no deadline; cancellation still kills the process group.
func numbersSetupCommand(test *testing.T, name string, arguments ...string) (*exec.Cmd, context.Context) {
	test.Helper()
	cancelContext, cancel := context.WithCancel(context.Background())
	return numbersCommandContext(test, cancelContext, cancel, name, arguments...), cancelContext
}

func numbersCommandContext(
	test *testing.T,
	callerContext context.Context,
	cancel context.CancelFunc,
	name string,
	arguments ...string,
) *exec.Cmd {
	test.Helper()
	command := exec.CommandContext(callerContext, name, arguments...)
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
	test.Cleanup(func() {
		cancel()
		if command.Process != nil && command.ProcessState == nil {
			if cancelError := command.Cancel(); cancelError != nil && !errors.Is(cancelError, os.ErrProcessDone) {
				test.Errorf("killing %s's process group: %v", name, cancelError)
			}
		}
	})
	return command
}

// numbersExecute reads a run's output through child_guard.Capture, to its end with no timer deciding when: exec's own
// copying under a one-second WaitDelay reported exec.ErrWaitDelay whenever the reads hadn't reached EOF a second after
// the child exited, so a port, Node, leaks or probe run that had finished could fail its shard under load (#n3gk22h's
// shape). Capture has no stall guard, and the runs lose nothing by it: child_guard.Run's windows (two minutes of
// silence, thirty before the first byte) are longer than the command's 90 s deadline, which ends a hung run sooner.
func numbersExecute(test *testing.T, environment []string, name string, arguments ...string) run {
	test.Helper()
	command, commandContext := numbersCommand(test, name, arguments...)
	if environment != nil {
		command.Env = append(os.Environ(), environment...)
	}
	stdout, stderr, captureError := child_guard.Capture(commandContext, command)
	var exitError *exec.ExitError
	if captureError != nil && !errors.As(captureError, &exitError) {
		test.Fatalf("running %s: %v", name, captureError)
	}
	return run{stdout: stdout, stderr: stderr, exitCode: command.ProcessState.ExitCode()}
}
func numbersOnNode(test *testing.T, path string, arguments ...string) run {
	test.Helper()
	runner, absolutePathError := filepath.Abs(filepath.Join(repository, "oracle", "node.mjs"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return numbersExecute(
		test,
		nil,
		"node",
		append([]string{"--disable-warning=ExperimentalWarning", runner, path}, arguments...)...,
	)
}
