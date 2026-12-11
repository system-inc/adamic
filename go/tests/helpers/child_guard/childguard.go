// Package child_guard runs Unix child process groups with output-based stall protection.
package child_guard

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"sync"
	"syscall"
	"time"
)

const DefaultFirstOutput = 30 * time.Minute
const DefaultStall = 2 * time.Minute
const DefaultCeiling = 60 * time.Minute

// FirstOutput is the silence allowed before the first byte; Stall applies thereafter.
// Options overrides the defaults. Zero durations select the defaults.
type Options struct {
	// Started runs synchronously after a successful start, before waiting or arming guard timers.
	// Callers can register the exact child PID with an existing hard-deadline owner.
	Started func(int)

	FirstOutput, Stall, Ceiling time.Duration
	// Unbounded disables the guard timers; command context cancellation still applies.
	Unbounded bool
}

type activity struct {
	progress chan struct{}
	sync.Mutex
	last time.Time
	seen bool
}

// Run starts an unstarted command in its own process group and waits for it.
// Output is forwarded to the command's original writers (nil means discard).
// Context commands also cancel the whole process group.
//
// Mutates: command is the caller's to run, so Run sets its process group and Cancel, and lays its watched writers
// over Stdout and Stderr while it runs, putting the caller's back before it returns.
func Run(command *exec.Cmd, options Options) error {
	if options.FirstOutput == 0 {
		options.FirstOutput = DefaultFirstOutput
	}
	if options.Stall == 0 {
		options.Stall = DefaultStall
	}
	if options.Ceiling == 0 {
		options.Ceiling = DefaultCeiling
	}
	if options.FirstOutput < 0 || options.Stall < 0 || options.Ceiling < 0 {
		return fmt.Errorf("child_guard: durations must be positive")
	}
	if command.SysProcAttr == nil {
		command.SysProcAttr = &syscall.SysProcAttr{}
	}
	command.SysProcAttr.Setpgid = true
	command.SysProcAttr.Pgid = 0
	if command.Cancel != nil {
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
	}
	originalOut, originalError := command.Stdout, command.Stderr
	defer func() { command.Stdout, command.Stderr = originalOut, originalError }()
	start := time.Now()
	activity := &activity{last: start, progress: make(chan struct{}, 1)}
	wrap := func(destination io.Writer) io.Writer {
		if destination == nil {
			return &watched{destination: io.Discard, activity: activity}
		}
		return &watched{destination: destination, activity: activity}
	}
	command.Stdout = wrap(originalOut)
	// Preserve exec's serialization when both streams share a writer.
	if originalOut != nil && reflect.TypeOf(originalOut).Comparable() && originalOut == originalError {
		command.Stderr = command.Stdout
	} else {
		command.Stderr = wrap(originalError)
	}
	if startError := command.Start(); startError != nil {
		return startError
	}
	if options.Started != nil {
		options.Started(command.Process.Pid)
	}
	if options.Unbounded {
		return command.Wait()
	}

	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	timer := time.NewTimer(min(options.FirstOutput, options.Ceiling))
	defer timer.Stop()
	for {
		select {
		case waitError := <-done:
			return waitError
		case <-activity.progress:
			timer.Reset(0)
		case <-timer.C:
			select {
			case waitError := <-done:
				return waitError
			default:
			}
			now := time.Now()
			activity.Lock()
			idle := now.Sub(activity.last)
			firstOutput := !activity.seen
			window := options.Stall
			if firstOutput {
				window = options.FirstOutput
			}
			activity.Unlock()
			elapsed := now.Sub(start)
			reason := ""
			if elapsed >= options.Ceiling {
				reason = "ceiling"
			} else if idle >= window {
				reason = "stalled"
			}
			if reason != "" {
				if killError := syscall.Kill(-command.Process.Pid, syscall.SIGKILL); killError != nil {
					return <-done
				}
				<-done
				load := "unavailable"
				if data, readError := os.ReadFile("/proc/loadavg"); readError == nil {
					if fields := strings.Fields(string(data)); len(fields) > 0 {
						load = fields[0]
					}
				}
				return &Error{
					Reason:      reason,
					Window:      window,
					FirstOutput: firstOutput,
					Command:     command.Path,
					Elapsed:     elapsed,
					Load:        load,
				}
			}
			timer.Reset(min(window-idle, options.Ceiling-elapsed))
		}
	}
}

// Capture runs an unstarted command to completion in its own process group and returns what it wrote to stdout and to
// stderr, each read to its end. No timer decides when the output is complete: once the command exits its group is
// killed, so a process it started that still holds an output pipe (a background job, a sanitizer's helper) can't keep
// a read open, and the reads end when the last writer has. The group is killed before the command is reaped, so its
// id can't have been reused; where that order isn't possible (see processGroup.reap) it isn't killed. exec.Cmd's own
// pipes with a WaitDelay instead close the reads a fixed time after the exit and report exec.ErrWaitDelay, so a run
// that was slow to finish them, or a descendant that held them, is red by chance (#n3gk22h).
//
// ctx bounds it: when ctx is done the group is killed, and a writer outside the group (one that left it with setsid)
// ends the reads with ctx's error. A kill ctx started has finished by the time Capture returns. A command bound to ctx
// should be exec.CommandContext with the same ctx. Its exit status is err's, as cmd.Run reports it.
func Capture(callerContext context.Context, command *exec.Cmd) (stdout, stderr []byte, captureError error) {
	var out bytes.Buffer
	var diagnostic bytes.Buffer
	captureToError := CaptureTo(callerContext, command, &out, &diagnostic)
	return out.Bytes(), diagnostic.Bytes(), captureToError
}

// CaptureTo is Capture with caller-provided destinations, allowing bounded output
// retention without a timer on either drain. Nil destinations discard output.
// Destinations are written concurrently and must not share unsynchronized state.
// A destination error is reported after draining the remainder to discard.
func CaptureTo(callerContext context.Context, command *exec.Cmd, stdout, stderr io.Writer) error {
	return captureTo(callerContext, command, []io.Writer{stdout, stderr}, killGroup)
}

// CaptureCombined is Capture with stdout and stderr on one pipe, read into output in the order the command wrote them,
// as exec.Cmd gives both one pipe when they are the same writer. The group is killed at the leader's exit just as
// Capture's is, so a descendant still holding the pipe can't keep the read open. A nil output discards both.
func CaptureCombined(callerContext context.Context, command *exec.Cmd, output io.Writer) error {
	return captureTo(callerContext, command, []io.Writer{output}, killGroup)
}

// captureTo is CaptureTo with the group's signal given, so a test can see when each kill lands. outputs is stdout and
// stderr, each read from a pipe of its own, or one writer that both streams share a pipe into.
//
// Mutates: command is the caller's to run, so captureTo sets its process group, and gives it the pipes' write ends as
// Stdout and Stderr while it runs, clearing them before it returns.
func captureTo(
	callerContext context.Context,
	command *exec.Cmd,
	outputs []io.Writer,
	signal func(leader int),
) (captureToError error) {
	if command.Stdout != nil || command.Stderr != nil {
		return fmt.Errorf("child_guard: output already configured")
	}
	if command.SysProcAttr == nil {
		command.SysProcAttr = &syscall.SysProcAttr{}
	}
	command.SysProcAttr.Setpgid = true
	command.SysProcAttr.Pgid = 0
	type pipe struct {
		read, write *os.File
		output      io.Writer
		copyError   error
	}
	pipes := make([]*pipe, len(outputs))
	// abandon is failure once every pipe made so far is closed, with the closes' own errors when they fail too.
	abandon := func(failure error) error {
		var closeErrors []error
		for _, pipe := range pipes {
			if pipe != nil {
				closeErrors = append(closeErrors, pipe.read.Close(), pipe.write.Close())
			}
		}
		if closeError := errors.Join(closeErrors...); closeError != nil {
			return errors.Join(failure, closeError)
		}
		return failure
	}
	for index, destination := range outputs {
		read, write, pipeError := os.Pipe()
		if pipeError != nil {
			return abandon(pipeError)
		}
		if destination == nil {
			destination = io.Discard
		}
		pipes[index] = &pipe{read: read, write: write, output: destination}
	}
	// *os.File writers go to the child as they are, so exec starts no copying of its own and Wait waits only for the
	// process; this process's write ends close once the child holds its own. With one pipe, both streams are its write
	// end.
	command.Stdout, command.Stderr = pipes[0].write, pipes[len(pipes)-1].write
	defer func() { command.Stdout, command.Stderr = nil, nil }()
	if startError := command.Start(); startError != nil {
		return abandon(startError)
	}
	var reads sync.WaitGroup
	for _, pipe := range pipes {
		// Ignored: the child holds its own copy of this end, and closing ours releases the descriptor even when close
		// reports an error, so the read still ends when the child's last writer does.
		pipe.write.Close()
		reads.Add(1)
		go func() {
			defer reads.Done()
			_, pipe.copyError = io.Copy(pipe.output, pipe.read)
			if pipe.copyError != nil {
				// A failing destination must not leave the child blocked on a full pipe.
				// Ignored: this drain only keeps the child writing; the destination's failure is already the error this
				// read reports, and the drain ends with the pipe either way.
				io.Copy(io.Discard, pipe.read)
			}
		}()
	}
	finished := make(chan struct{})
	go func() { reads.Wait(); close(finished) }()
	group := &processGroup{leader: command.Process.Pid, signal: signal}
	killed := make(chan struct{})
	stop := context.AfterFunc(callerContext, func() {
		defer close(killed)
		group.kill()
	})
	captureToError = group.reap(command)
	if !stop() {
		// ctx ended and its kill has started. One that takes the group's lock after the reap finds the leader reaped
		// and signals nothing; waiting for it here means none is still running once captureTo returns.
		<-killed
	}
	closeReads := func() {
		for _, pipe := range pipes {
			// Ignored: the read ends are only read, and closeReads runs a second time after captureEnd has closed
			// them when ctx ended first, so a close's error, `os.ErrClosed` then, loses nothing read.
			pipe.read.Close()
		}
	}
	if held := captureEnd(callerContext, finished, closeReads); captureToError == nil && held != nil {
		captureToError = fmt.Errorf(
			"child_guard: %s's output is still held by a process outside its group: %w",
			command.Path,
			held,
		)
	}
	closeReads()
	for _, pipe := range pipes {
		if captureToError == nil {
			captureToError = pipe.copyError
		}
	}
	return captureToError
}

// captureEnd waits for Capture's reads to finish, or for ctx: then it closes the reads, waits for them to stop and
// returns ctx's error. Reads that finished as ctx ended are whole, whichever a select would pick, so they return nil.
func captureEnd(callerContext context.Context, finished <-chan struct{}, closeReads func()) error {
	select {
	case <-finished:
		return nil
	case <-callerContext.Done():
		select {
		case <-finished:
			return nil
		default:
		}
		closeReads()
		<-finished
		return callerContext.Err()
	}
}

// killGroup sends `SIGKILL` to the process group whose id is leader. It refuses a leader below 2: 1 would make it
// Kill(-1), every process this user owns, and 0 Kill(0), this process's own group.
func killGroup(leader int) {
	if leader < 2 {
		return
	}
	// Ignored: a group with nothing left in it answers `ESRCH`, the usual case once the leader has exited alone, and a
	// group that can't be signalled is still reaped by cmd.Wait, its reads then ended by ctx.
	syscall.Kill(-leader, syscall.SIGKILL)
}

// CombinedOutput is Run with both streams captured in one buffer.
//
// Mutates: command is the caller's to run, so CombinedOutput gives it the buffer as Stdout and Stderr while it runs,
// clearing them before it returns.
func CombinedOutput(command *exec.Cmd, options Options) ([]byte, error) {
	if command.Stdout != nil || command.Stderr != nil {
		return nil, fmt.Errorf("child_guard: output already configured")
	}
	var buffer bytes.Buffer
	command.Stdout, command.Stderr = &buffer, &buffer
	runError := Run(command, options)
	command.Stdout, command.Stderr = nil, nil
	return buffer.Bytes(), runError
}
