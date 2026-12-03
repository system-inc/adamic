// Package boundedrun bounds child lifetimes and kills their complete process groups.
package boundedrun

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Probe allows slow network filesystems and toolchain discovery. Build allows cold
// Go/toolchain work (observed setup 32.8s; historical cold setup 114s). The
// gate records a 918s package. Shard exceeds Go's existing 60m
// test timeout by 10m for compilation and reporting. Execution limits stay caller-owned.
const (
	Probe = 30 * time.Second
	Build = 10 * time.Minute
	Shard = 70 * time.Minute
)

// WithTimeout supplies the execution clock. The default is the standard immediate
// deadline; nonparallel tests may replace it to arm only after child readiness.
var WithTimeout = context.WithTimeout

// Cmd owns a child and its bounded wait.
type Cmd struct {
	*exec.Cmd
	context context.Context
}

// Command bounds execution and pipe draining. Release its context after reaping,
// including failed starts. Successful completion also stops residual descendants.
func Command(limit time.Duration, name string, arguments ...string) (*Cmd, func()) {
	childLimit := limit
	if cap, parseError := strconv.ParseFloat(
		os.Getenv("ADAMIC_CHILD_DEADLINE"),
		64,
	); parseError == nil && cap > 0 && cap < limit.Seconds() {
		childLimit = time.Duration(cap * float64(time.Second))
	}
	timeoutContext, cancel := WithTimeout(context.Background(), childLimit)
	command := CommandContext(timeoutContext, name, arguments...)
	return command, cancel
}

func (command *Cmd) finish(sourceError error) error {
	// Ignored: this sweeps descendants the leader left in its group, which answers os.ErrProcessDone when none are,
	// and the leader's own result below is the outcome either way.
	Kill(command.Cmd)
	if command.context.Err() != nil {
		return fmt.Errorf("child %s: %w; process group killed", command.Path, context.Cause(command.context))
	}
	if errors.Is(sourceError, exec.ErrWaitDelay) {
		return fmt.Errorf(
			"child %s: output pipe deadline exceeded; process group killed: %w",
			command.Path,
			sourceError,
		)
	}
	return sourceError
}
func (command *Cmd) Wait() error {
	done := make(chan error, 1)
	go func() { done <- command.Cmd.Wait() }()
	select {
	case waitError := <-done:
		return command.finish(waitError)
	case <-command.context.Done():
		// Ignored: the deadline has already decided this wait fails, finish reports it, and the timer below bounds
		// the reap whether or not this kill landed.
		Kill(command.Cmd)
		// Reaping itself must not hold the tool forever (for example a child stuck
		// in kernel I/O). `SIGKILL` is issued immediately, with at most 2s to reap.
		timer := time.NewTimer(2 * time.Second)
		defer timer.Stop()
		select {
		case waitError := <-done:
			return command.finish(waitError)
		case <-timer.C:
			return command.finish(command.context.Err())
		}
	}
}
func (command *Cmd) Run() error {
	if startError := command.Start(); startError != nil {
		return startError
	}
	return command.Wait()
}
func (command *Cmd) CombinedOutput() ([]byte, error) {
	if command.Stdout != nil || command.Stderr != nil {
		return nil, errors.New("boundedrun: output already set")
	}
	var output captureBuffer
	command.Stdout, command.Stderr = &output, &output
	runError := command.Run()
	return output.Bytes(), runError
}
func (command *Cmd) Output() ([]byte, error) {
	if command.Stdout != nil {
		return nil, errors.New("boundedrun: stdout already set")
	}
	var output captureBuffer
	command.Stdout = &output
	runError := command.Run()
	return output.Bytes(), runError
}

func CommandContext(callerContext context.Context, name string, arguments ...string) *Cmd {
	if _, ok := callerContext.Deadline(); !ok {
		// Invariant: Command, the one caller, makes this context with WithTimeout, and every clock installed there,
		// the default and the test fixtures' ready clocks, sets a deadline.
		panic("boundedrun: child deadline required")
	}
	command := exec.CommandContext(callerContext, name, arguments...)
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error {
		// Ignored: the kill below is what the deadline needs, and this line is only the operator's note of what it
		// stops, so a note that never landed changes nothing the caller sees.
		fmt.Fprintf(
			os.Stderr,
			"child %s %v: deadline/cancellation expired; killing process group; descendants=%v\n",
			name,
			arguments,
			descendantNames(command.Process.Pid),
		)
		return Kill(command)
	}
	// WaitDelay also covers a leader that exited while a descendant holds a pipe.
	command.WaitDelay = time.Second
	return &Cmd{command, callerContext}
}

// Kill stops all members of the child's group, including grandchildren.
func Kill(command *exec.Cmd) error {
	if command.Process == nil {
		return os.ErrProcessDone
	}
	killError := syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
	if killError == syscall.ESRCH {
		return os.ErrProcessDone
	}
	return killError
}

// Register isolates an operation whose dependency starts unbounded children. The
// enclosing group deadline covers every inherited clang/ar child without changing
// native's runtime cache keys. Registration also works in Go test executables.
func Register(name string, operation func([]string) (string, error)) {
	if len(os.Args) < 2 || os.Args[1] != "--adamic-bounded-"+name {
		return
	}
	value, operationError := operation(os.Args[2:])
	if operationError != nil {
		// Ignored: exit 1 already reports the failure to Operation, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, operationError)
		os.Exit(1)
	}
	// stdout is the reply Operation reads, so a reply that never fully landed exits 1 rather than pass a partial value.
	if _, printError := fmt.Print(value); printError != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func Operation(limit time.Duration, name string, arguments ...string) (string, error) {
	executable, executableError := os.Executable()
	if executableError != nil {
		return "", executableError
	}
	command, release := Command(limit, executable, append([]string{"--adamic-bounded-" + name}, arguments...)...)
	defer release()
	output, combinedOutputError := command.CombinedOutput()
	if combinedOutputError != nil {
		return "", fmt.Errorf("child %s: %w: %s", name, combinedOutputError, output)
	}
	return string(output), nil
}

func descendantNames(pid int) []string {
	tasks, globError := filepath.Glob(fmt.Sprintf("/proc/%d/task/*/children", pid))
	if globError != nil {
		return nil
	}
	var children []byte
	for _, task := range tasks {
		data, readError := os.ReadFile(task)
		if readError != nil {
			// A thread that ended since the glob listed it has no children left to name.
			continue
		}
		children = append(children, data...)
		children = append(children, ' ')
	}

	var names []string
	for _, child := range strings.Fields(string(children)) {
		number, parseError := strconv.Atoi(child)
		if parseError != nil {
			continue
		}
		name, readError := os.ReadFile(fmt.Sprintf("/proc/%d/comm", number))
		if readError != nil {
			// A child that exited since its parent listed it has no name and no descendants left to name.
			continue
		}
		names = append(names, strings.TrimSpace(string(name)))
		names = append(names, descendantNames(number)...)
	}
	return names
}

// Copies may still be winding down after the bounded reap grace. Snapshot under
// a lock so a returned capture never races with a late writer.
type captureBuffer struct {
	mutex sync.Mutex
	bytes.Buffer
}

func (buffer *captureBuffer) Write(data []byte) (int, error) {
	buffer.mutex.Lock()
	defer buffer.mutex.Unlock()
	return buffer.Buffer.Write(data)
}
func (buffer *captureBuffer) Bytes() []byte {
	buffer.mutex.Lock()
	defer buffer.mutex.Unlock()
	return append([]byte(nil), buffer.Buffer.Bytes()...)
}
