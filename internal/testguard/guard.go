// Package testguard runs test commands with a child CPU hang guard.
// It uses POSIX CPU limits and process groups, like the native test tooling.
package testguard

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const marker = "ADAMIC_TEST_CPU_CHILD"
const Budget = 10 * time.Minute
const Ceiling = 60 * time.Minute

// Re-exec the importing test binary, then replace it with the original child.
// `RLIMIT_CPU` counts this process's own CPU, never time waiting for a core.
// The hard limit prevents a child handling `SIGXCPU` from evading the guard.
func init() {
	if os.Getenv(marker) != "1" {
		return
	}
	if len(os.Args) < 4 || os.Args[1] != "--adamic-cpu-child" {
		os.Exit(125)
	}
	seconds, parseError := strconv.ParseUint(os.Args[2], 10, 64)
	if parseError != nil {
		os.Exit(125)
	}
	if setrlimitError := syscall.Setrlimit(
		syscall.RLIMIT_CPU,
		&syscall.Rlimit{Cur: seconds, Max: seconds + 1},
	); setrlimitError != nil {
		// Ignored: exit 125 already reports the failed setup, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "child CPU guard setup:", setrlimitError)
		os.Exit(125)
	}
	// The original child runs without the marker, so its own testguard init leaves it alone.
	environment := slices.DeleteFunc(os.Environ(), func(entry string) bool {
		return strings.HasPrefix(entry, marker+"=")
	})
	argv := os.Args[3:]
	if execError := syscall.Exec(argv[0], argv, environment); execError != nil {
		// Ignored: exit 125 already reports the failed exec, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "child CPU guard exec:", execError)
		os.Exit(125)
	}
}

// PrepareCPU installs Run's re-exec CPU limit without starting the command.
// Callers using childguard must retain Run's wall ceiling themselves.
//
// Mutates: command its Path, Args, Env and process group become the re-exec through this binary's CPU guard, the
// preparation the caller hands it over for, and the caller starts that same command afterwards.
func PrepareCPU(command *exec.Cmd, budget time.Duration) error {
	if command.Err != nil {
		return command.Err
	}
	executable, executableError := os.Executable()
	if executableError != nil {
		return executableError
	}
	argv := append([]string{command.Path}, command.Args[1:]...)
	seconds := uint64((budget + time.Second - 1) / time.Second)
	command.Path = executable
	command.Args = append([]string{executable, "--adamic-cpu-child", strconv.FormatUint(seconds, 10)}, argv...)
	if command.Env == nil {
		command.Env = command.Environ()
	}
	command.Env = append(command.Env, marker+"=1")
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return nil
}

// Run preserves the command's streams, directory and environment. Ordinary exit
// errors retain their type. Only guard failures are wrapped with a named reason.
func Run(command *exec.Cmd, budget, ceiling time.Duration) error {
	label := strings.Join(command.Args, " ")
	if prepareCpuError := PrepareCPU(command, budget); prepareCpuError != nil {
		return prepareCpuError
	}
	var waitError error
	if startError := command.Start(); startError != nil {
		return startError
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	timer := time.NewTimer(ceiling)
	defer timer.Stop()
	select {
	case waitError = <-done:
		// Clean up descendants even if the group leader exited first.
		// Ignored: the leader's own result below is the outcome, and this kill only sweeps descendants left in its
		// group, which answers `ESRCH` when none are.
		syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
	case <-timer.C:
		killError := syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
		<-done
		if killError != nil && !errors.Is(killError, syscall.ESRCH) {
			return fmt.Errorf(
				"%s: wall backstop exceeded: ceiling %s: killing its process group: %w",
				label,
				ceiling,
				killError,
			)
		}
		return fmt.Errorf("%s: wall backstop exceeded: ceiling %s", label, ceiling)
	}
	if waitError != nil && command.ProcessState != nil {
		cpu := command.ProcessState.UserTime() + command.ProcessState.SystemTime()
		status, isWaitStatus := command.ProcessState.Sys().(syscall.WaitStatus)
		if !isWaitStatus {
			// Invariant: this package builds only where syscall has Setrlimit and Kill, the POSIX systems, and there
			// os.ProcessState.Sys is always a syscall.WaitStatus.
			panic(fmt.Sprintf("process state is %T, not a syscall.WaitStatus", command.ProcessState.Sys()))
		}
		if status.Signaled() &&
			(status.Signal() == syscall.SIGXCPU || (status.Signal() == syscall.SIGKILL && cpu >= budget)) {
			return fmt.Errorf("%s: child CPU hang guard exceeded: CPU %s, budget %s: %w", label, cpu, budget, waitError)
		}
	}
	return waitError
}
