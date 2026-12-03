package oracle

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestSignalTERMDefaultSource(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGTERM, false, "Source")
}

func TestSignalTERMDefaultNative(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGTERM, false, "Native")
}

func TestSignalTERMDefaultBackend(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGTERM, false, "Backend")
}

func TestSignalTERMInheritedSource(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGTERM, true, "Source")
}

func TestSignalTERMInheritedNative(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGTERM, true, "Native")
}

func TestSignalTERMInheritedBackend(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGTERM, true, "Backend")
}

func TestSignalINTDefaultSource(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGINT, false, "Source")
}

func TestSignalINTDefaultNative(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGINT, false, "Native")
}

func TestSignalINTDefaultBackend(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGINT, false, "Backend")
}

func TestSignalINTInheritedSource(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGINT, true, "Source")
}

func TestSignalINTInheritedNative(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGINT, true, "Native")
}

func TestSignalINTInheritedBackend(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGINT, true, "Backend")
}

func TestSignalHUPDefaultSource(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGHUP, false, "Source")
}

func TestSignalHUPDefaultNative(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGHUP, false, "Native")
}

func TestSignalHUPDefaultBackend(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGHUP, false, "Backend")
}

func TestSignalHUPInheritedSource(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGHUP, true, "Source")
}

func TestSignalHUPInheritedNative(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGHUP, true, "Native")
}

func TestSignalHUPInheritedBackend(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGHUP, true, "Backend")
}

func TestSignalQUITDefaultSource(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGQUIT, false, "Source")
}

func TestSignalQUITDefaultNative(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGQUIT, false, "Native")
}

func TestSignalQUITDefaultBackend(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGQUIT, false, "Backend")
}

func TestSignalQUITInheritedSource(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGQUIT, true, "Source")
}

func TestSignalQUITInheritedNative(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGQUIT, true, "Native")
}

func TestSignalQUITInheritedBackend(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGQUIT, true, "Backend")
}

func TestSignalUSR2DefaultSource(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGUSR2, false, "Source")
}

func TestSignalUSR2DefaultNative(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGUSR2, false, "Native")
}

func TestSignalUSR2DefaultBackend(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGUSR2, false, "Backend")
}

func TestSignalUSR2InheritedSource(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGUSR2, true, "Source")
}

func TestSignalUSR2InheritedNative(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGUSR2, true, "Native")
}

func TestSignalUSR2InheritedBackend(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGUSR2, true, "Backend")
}

func TestSignalALRMDefaultSource(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGALRM, false, "Source")
}

func TestSignalALRMDefaultNative(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGALRM, false, "Native")
}

func TestSignalALRMDefaultBackend(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGALRM, false, "Backend")
}

func TestSignalALRMInheritedSource(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGALRM, true, "Source")
}

func TestSignalALRMInheritedNative(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGALRM, true, "Native")
}

func TestSignalALRMInheritedBackend(test *testing.T) {
	test.Parallel()
	signalLeg(test, syscall.SIGALRM, true, "Backend")
}

// The program ignores `SIGUSR1` and `SIGXFSZ` itself, as Node does: Node's `SIGUSR1` opens its inspector and the
// program goes on, and a file-size limit is a failed write, never a killed process. The runtime installs its stop
// handler on every one of stop_signals and every real-time signal without asking what each held (adamic.c,
// stop_with, #7z36qn6), which is right only while none of them is one of these. So a native program gets each
// signal, must still be working after it, and is then stopped by `SIGTERM` with its line. Native only: Node writes
// its inspector's banner to stderr on `SIGUSR1`, so its leg would differ by design.
func TestSignalUSR1IgnoredByTheProgramNative(test *testing.T) {
	test.Parallel()
	ignoredLeg(test, syscall.SIGUSR1)
}

func TestSignalXFSZIgnoredByTheProgramNative(test *testing.T) {
	test.Parallel()
	ignoredLeg(test, syscall.SIGXFSZ)
}

func ignoredLeg(test *testing.T, ignored syscall.Signal) {
	test.Helper()
	_, binary, _ := sanitized(test, "internal/oracle/testdata/killed_after_output.a")
	timeoutContext, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	command := exec.CommandContext(timeoutContext, binary)
	command.Env = append(os.Environ(), "ASAN_OPTIONS=detect_leaks=0")
	var stdout lockedBuffer
	var stderr lockedBuffer
	command.Stdout, command.Stderr = &stdout, &stderr
	if startError := command.Start(); startError != nil {
		test.Fatal(startError)
	}
	// Ignored: once the program has been waited for, Kill fails by design; before that, only a failure already
	// reported leaves this to end the program the test gave up on.
	defer command.Process.Kill()
	// working waits until the program has spent its CPU time up to at least seconds. A program that has died, or sits
	// stopped, never gets there, and the context ends the wait.
	working := func(seconds float64, when string) {
		for cpuSeconds(test, command.Process.Pid) < seconds {
			if timeoutContext.Err() != nil {
				// Ignored: the context has ended, so CommandContext is killing the program too, and a kill that fails
				// finds it already gone, which the Wait below collects either way.
				command.Process.Kill()
				// Ignored: the program was killed, so Wait reports that, and the failure below prints its state.
				command.Wait()
				test.Fatalf(
					"%s %s: the program stopped working: %v, stdout %q stderr %q",
					ignored,
					when,
					command.ProcessState,
					stdout.String(),
					stderr.String(),
				)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	working(0.5, "before")
	if signalError := command.Process.Signal(ignored); signalError != nil {
		test.Fatal(signalError)
	}
	working(cpuSeconds(test, command.Process.Pid)+0.3, "after it was sent")
	if signalError := command.Process.Signal(syscall.SIGTERM); signalError != nil {
		test.Fatal(signalError)
	}
	var exit *exec.ExitError
	if waitError := command.Wait(); waitError != nil && !errors.As(waitError, &exit) {
		test.Fatal(waitError)
	}
	status, isWaitStatus := command.ProcessState.Sys().(syscall.WaitStatus)
	if !isWaitStatus {
		test.Fatalf("the program's wait status is a %T", command.ProcessState.Sys())
	}
	if !status.Signaled() ||
		status.Signal() != syscall.SIGTERM ||
		stderr.String() != "" ||
		stdout.String() != "started, about to work for a long time\n" {
		test.Fatalf(
			"%s then SIGTERM: want killed by SIGTERM with its complete line; got %v stdout %q stderr %q",
			ignored,
			status,
			stdout.String(),
			stderr.String(),
		)
	}
}

func signalLeg(test *testing.T, stop syscall.Signal, ignored bool, leg string) {
	test.Helper()
	const fixture = "internal/oracle/testdata/killed_after_output.a"
	path, absolutePathError := filepath.Abs(filepath.Join(repository, fixture))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	name := "node"
	arguments := []string{"--disable-warning=ExperimentalWarning", filepath.Join(repository, "oracle/node.mjs"), path}
	if leg != "Source" {
		_, binary, script := sanitized(test, fixture)
		if leg == "Native" {
			name, arguments = binary, nil
		} else {
			arguments[len(arguments)-1] = script
		}
	}
	if ignored {
		arguments = append([]string{"-c", `trap "" TERM INT HUP QUIT USR2 ALRM; exec "$0" "$@"`, name}, arguments...)
		name = "sh"
	}
	timeoutContext, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	command := exec.CommandContext(timeoutContext, name, arguments...)
	command.Env = append(os.Environ(), "ASAN_OPTIONS=detect_leaks=0")
	var stdout lockedBuffer
	var stderr lockedBuffer
	command.Stdout, command.Stderr = &stdout, &stderr
	if startError := command.Start(); startError != nil {
		test.Fatal(startError)
	}
	// Ignored: once the program has been waited for, Kill fails by design; before that, only a failure already
	// reported leaves this to end the program the test gave up on.
	defer command.Process.Kill()
	ready := func() bool {
		if leg == "Native" {
			return cpuSeconds(test, command.Process.Pid) >= 0.5
		}
		return bytes.Contains(stdout.Bytes(), []byte("\n"))
	}
	for !ready() {
		if timeoutContext.Err() != nil {
			// Ignored: the ended context has killed the program, so Wait reports that; it is here to collect what the
			// program wrote to stderr before the failure below prints it.
			command.Wait()
			test.Fatalf("%s never became ready: %s", leg, stderr.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if signalError := command.Process.Signal(stop); signalError != nil {
		test.Fatal(signalError)
	}
	var exit *exec.ExitError
	if waitError := command.Wait(); waitError != nil && !errors.As(waitError, &exit) {
		test.Fatal(waitError)
	}
	status, isWaitStatus := command.ProcessState.Sys().(syscall.WaitStatus)
	if !isWaitStatus {
		test.Fatalf("the program's wait status is a %T", command.ProcessState.Sys())
	}
	if !status.Signaled() ||
		status.Signal() != stop ||
		stderr.String() != "" ||
		stdout.String() != "started, about to work for a long time\n" {
		test.Fatalf(
			"%s ignored=%v: want killed by %s with its complete line; got %v stdout %q stderr %q",
			leg,
			ignored,
			stop,
			status,
			stdout.String(),
			stderr.String(),
		)
	}
}
