package child_guard

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

func TestChild(test *testing.T) {
	test.Parallel()
	mode := os.Getenv("CHILDGUARD_TEST")
	if mode == "" {
		return
	}
	// write is the child's output, and a write that doesn't land fails the child, whose parent then reads its exit
	// and the output it never got.
	write := func(file *os.File, text string) {
		if _, writeError := file.WriteString(text); writeError != nil {
			test.Fatalf("child %s writing %q: %v", mode, text, writeError)
		}
	}
	switch mode {
	case "silent":
		time.Sleep(time.Hour)
	case "progress":
		time.Sleep(3 * time.Second)
		for index := 0; index < 5; index++ {
			write(os.Stdout, "progress\n")
			time.Sleep(time.Second)
		}
	case "stall":
		write(os.Stderr, "once\n")
		time.Sleep(time.Hour)
	case "ceiling":
		for {
			write(os.Stdout, "progress\n")
			time.Sleep(20 * time.Millisecond)
		}
	case "finish":
		write(os.Stdout, "ready\n")
		time.Sleep(100 * time.Millisecond)
		write(os.Stdout, "done\n")
	case "exit":
		os.Exit(7)
	case "interleave":
		// Stdout and stderr in turn, then whether the two are one file, which they are only on one shared pipe.
		write(os.Stdout, "one\n")
		write(os.Stderr, "two\n")
		write(os.Stdout, "three\n")
		stdoutInfo, stdoutError := os.Stdout.Stat()
		stderrInfo, stderrError := os.Stderr.Stat()
		if stdoutError != nil || stderrError != nil {
			test.Fatalf("child %s reading its streams: %v, %v", mode, stdoutError, stderrError)
		}
		write(os.Stdout, fmt.Sprintf("shared %t\n", os.SameFile(stdoutInfo, stderrInfo)))
	case "descendant", "escaped":
		// A silent descendant that inherits this process's stdout and stderr and outlives it; "escaped" leaves the
		// group.
		grandchild := child("silent")
		grandchild.Stdout, grandchild.Stderr = os.Stdout, os.Stderr
		if mode == "escaped" {
			grandchild.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		}
		if startError := grandchild.Start(); startError != nil {
			test.Fatalf("child %s starting its descendant: %v", mode, startError)
		}
		write(os.Stdout, fmt.Sprintf("parent %d\n", grandchild.Process.Pid))
	case "large":
		line := strings.Repeat("x", 1023) + "\n"
		done := make(chan error, 1)
		go func() {
			for range 1024 {
				if _, writeError := os.Stderr.WriteString(line); writeError != nil {
					done <- writeError
					return
				}
			}
			done <- nil
		}()
		for range 1024 {
			write(os.Stdout, line)
		}
		if stderrError := <-done; stderrError != nil {
			test.Fatalf("child %s writing stderr: %v", mode, stderrError)
		}
	}
	os.Exit(0)
}
func child(mode string) *exec.Cmd {
	command := exec.Command(os.Args[0], "-test.run=^TestChild$")
	command.Env = append(os.Environ(), "CHILDGUARD_TEST="+mode, "GORACE=atexit_sleep_ms=0")
	return command
}

// Not parallel: child-process scheduling on this machine determines the 5s first-output, 2s stall and 12s ceiling
// windows.
func TestProgress(test *testing.T) {
	var out bytes.Buffer
	command := child("progress")
	command.Stdout = &out
	if runError := Run(
		command,
		Options{FirstOutput: 5 * time.Second, Stall: 2 * time.Second, Ceiling: 12 * time.Second},
	); runError != nil {
		test.Fatalf("progressing child killed: %v", runError)
	}
	if strings.Count(out.String(), "progress\n") != 5 {
		test.Fatalf("output lost: %q", out.String())
	}
}

// The child writes once and never again, so the guard ends it at the stall window, by the guard's own reading never
// short of it. A guard that didn't take up the stall window at the first output would end it at the ceiling, a minute
// away, and say so; how long the child took to start, and how late past the window the guard fires, are the machine's
// load, not the guard's.
func TestStalled(test *testing.T) {
	test.Parallel()
	var out bytes.Buffer
	command := child("stall")
	command.Stderr = &out
	runError := Run(
		command,
		Options{FirstOutput: time.Minute, Stall: 200 * time.Millisecond, Ceiling: time.Minute},
	)
	var guard *Error
	if !errors.As(runError, &guard) ||
		guard.Reason != "stalled" ||
		guard.FirstOutput ||
		guard.Window != 200*time.Millisecond ||
		!strings.Contains(runError.Error(), "stalled: no output for 200ms after") {
		test.Fatalf("want stalled, got %v", runError)
	}
	if guard.Elapsed < 200*time.Millisecond {
		test.Fatalf("the stall fired at %s, before its 200ms", guard.Elapsed)
	}
	if out.String() != "once\n" {
		test.Fatalf("stderr lost: %q", out.String())
	}
}

// The child writes every 20 ms and never ends, so only the ceiling can end it: Run returning with the ceiling's error
// is the guard firing, and its Elapsed, the guard's own reading, is never short of the ceiling. A ceiling that never
// fires runs until the unit's budget, which is red; how late past 400ms it fires is the box's load, not the guard's.
// The stall window is a minute, so a child the load keeps from writing for a while isn't ended by it first.
func TestCeiling(test *testing.T) {
	test.Parallel()
	runError := Run(child("ceiling"), Options{Stall: time.Minute, Ceiling: 400 * time.Millisecond})
	var guard *Error
	if !errors.As(runError, &guard) || guard.Reason != "ceiling" || !strings.HasPrefix(runError.Error(), "ceiling: ") {
		test.Fatalf("want ceiling, got %v", runError)
	}
	if guard.Elapsed < 400*time.Millisecond {
		test.Fatalf("the ceiling fired at %s, before its 400ms", guard.Elapsed)
	}
}
func TestExitIsNotGuardError(test *testing.T) {
	test.Parallel()
	runError := Run(child("exit"), Options{})
	var guard *Error
	var exit *exec.ExitError
	if errors.As(runError, &guard) || !errors.As(runError, &exit) || exit.ExitCode() != 7 {
		test.Fatalf("wrong exit error: %v", runError)
	}
}

// The stall kills the whole group: Run returns once the last of it has let go of the output pipe, and a descendant the
// kill left alive holds it for a minute and then says it outlived it, which is red. The stall's window opens at the
// shell's first line, and the ceiling is a minute away, so a shell slow to start is no ceiling. Mutant: the stall kills
// the shell alone.
func TestKillsProcessGroup(test *testing.T) {
	test.Parallel()
	command := exec.Command("sh", "-c", "(sleep 60; echo outlived) & echo started; wait")
	var output bytes.Buffer
	command.Stdout = &output
	runError := Run(command, Options{Stall: 200 * time.Millisecond, Ceiling: time.Minute})
	var guard *Error
	if !errors.As(runError, &guard) || guard.Reason != "stalled" {
		test.Fatalf("want stalled group, got %v, output %q", runError, output.String())
	}
	if output.String() != "started\n" {
		test.Fatalf("the stalled group wrote %q, want its first line alone", output.String())
	}
}

// The child never writes, so the guard ends it at the first-output window, by the guard's own reading never short of
// it. A guard that waited past that window would end it at the ceiling, a minute away, and say so; how late past the
// window it fires is the machine's load, not the guard's.
func TestNoFirstOutput(test *testing.T) {
	test.Parallel()
	runError := Run(
		child("silent"),
		Options{FirstOutput: 300 * time.Millisecond, Stall: 100 * time.Millisecond, Ceiling: time.Minute},
	)
	var guard *Error
	if !errors.As(runError, &guard) ||
		guard.Reason != "stalled" ||
		!guard.FirstOutput ||
		guard.Window != 300*time.Millisecond ||
		!strings.Contains(runError.Error(), "no first output for 300ms") {
		test.Fatalf("want first-output stall, got %v", runError)
	}
	if guard.Elapsed < 300*time.Millisecond {
		test.Fatalf("the first-output stall fired at %s, before its 300ms", guard.Elapsed)
	}
}

// Leave Stall unset to exercise the default window after the first output.
func TestChildFinishesWithinDefaultStallWindow(test *testing.T) {
	test.Parallel()
	out, combinedOutputError := CombinedOutput(
		child("finish"),
		Options{FirstOutput: 5 * time.Second, Ceiling: 5 * time.Second},
	)
	if combinedOutputError != nil {
		test.Fatalf("child finishing within its window reported an error: %v (output %q)", combinedOutputError, out)
	}
	if string(out) != "ready\ndone\n" {
		test.Fatalf("output lost: got %q, want ready and done", out)
	}
}

func TestRunRestoresStdout(test *testing.T) {
	test.Parallel()
	var out bytes.Buffer
	command := child("finish")
	command.Stdout = &out
	if runError := Run(command, Options{}); runError != nil {
		test.Fatal(runError)
	}
	if command.Stdout != &out {
		test.Fatalf("stdout was not restored: got %T, want original buffer", command.Stdout)
	}
}

func TestStalledReportsSystemLoad(test *testing.T) {
	test.Parallel()
	readLoad := func() string {
		test.Helper()
		data, readError := os.ReadFile("/proc/loadavg")
		if os.IsNotExist(readError) {
			test.Skip("system has no /proc/loadavg load source")
		}
		if readError != nil {
			test.Fatal(readError)
		}
		fields := strings.Fields(string(data))
		if len(fields) == 0 {
			test.Fatal("empty /proc/loadavg")
		}
		return fields[0]
	}
	// The kernel updates load periodically. Compare only runs bracketed by
	// matching source values so an update during Run cannot make this flaky.
	for attempt := 0; attempt < 5; attempt++ {
		before := readLoad()
		runError := Run(
			child("stall"),
			Options{FirstOutput: 5 * time.Second, Stall: 50 * time.Millisecond, Ceiling: 5 * time.Second},
		)
		var guard *Error
		if !errors.As(runError, &guard) || guard.Reason != "stalled" {
			test.Fatalf("want stalled error, got %v", runError)
		}
		after := readLoad()
		if before != after {
			continue
		}
		if guard.Load != before {
			test.Fatalf("reported load %q, system load source gives %q", guard.Load, before)
		}
		return
	}
	test.Fatal("system load changed during every guard run")
}

// A descendant in the command's group that holds its output past its exit is killed with the group, so Capture
// returns what the command wrote, with no error, as soon as the command exits, not when the descendant would have. The
// descendant sleeps for an hour, so a Capture that waited on it would run into test_deadline's teardown, which is red:
// Capture returning at all with the parent's line is the claim.
func TestCaptureReadsPastADescendant(test *testing.T) {
	test.Parallel()
	teardownContext := test_deadline.Context(test)
	stdout, stderr, captureError := Capture(teardownContext, child("descendant"))
	if teardownContext.Err() != nil || captureError != nil || !strings.HasPrefix(string(stdout), "parent ") ||
		len(stderr) != 0 {
		test.Fatalf("err %v, stdout %q, stderr %q", captureError, stdout, stderr)
	}
	pid, parseError := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(string(stdout), "parent ")))
	if parseError != nil || pid < 2 {
		test.Fatalf("the parent printed no descendant's pid: %q, %v", stdout, parseError)
	}
	// Killed with the group: the signal reaches it at once, so it is gone or a zombie waiting for its new parent. The
	// poll reads its state from /proc until then, with no clock of its own.
	for runtime.GOOS == "linux" && !descendantGone(pid) {
		if teardownContext.Err() != nil {
			test.Fatalf("descendant %d still runs after Capture returned, at the test's deadline", pid)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// CaptureCombined gives both streams one pipe, so what the command wrote comes out in the order it wrote it.
func TestCaptureCombinedKeepsTheStreamsInOrder(test *testing.T) {
	test.Parallel()
	var output bytes.Buffer
	if captureError := CaptureCombined(
		test_deadline.Context(test),
		child("interleave"),
		&output,
	); captureError != nil || output.String() != "one\ntwo\nthree\nshared true\n" {
		test.Fatalf("err %v, output %q", captureError, output.String())
	}
}

// CaptureCombined kills the group at the leader's exit as Capture does, so a descendant holding the one pipe for an
// hour can't keep the read open: CaptureCombined returning at all, before test_deadline's teardown, is the claim.
func TestCaptureCombinedReadsPastADescendant(test *testing.T) {
	test.Parallel()
	teardownContext := test_deadline.Context(test)
	var output bytes.Buffer
	captureError := CaptureCombined(teardownContext, child("descendant"), &output)
	if teardownContext.Err() != nil || captureError != nil || !strings.HasPrefix(output.String(), "parent ") {
		test.Fatalf("err %v, output %q", captureError, output.String())
	}
	pid, parseError := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(output.String(), "parent ")))
	if parseError != nil || pid < 2 {
		test.Fatalf("the parent printed no descendant's pid: %q, %v", output.String(), parseError)
	}
	for runtime.GOOS == "linux" && !descendantGone(pid) {
		if teardownContext.Err() != nil {
			test.Fatalf("descendant %d still runs after CaptureCombined returned, at the test's deadline", pid)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// descendantGone reports whether pid, a descendant this test's child printed, has exited: its /proc entry is gone, or
// it is a zombie waiting for its new parent. It reads /proc alone, so a pid this process didn't start is never
// signalled; off Linux it says nothing and the caller doesn't ask.
func descendantGone(pid int) bool {
	_, statError := os.Stat(fmt.Sprintf("/proc/%d", pid))
	return errors.Is(statError, fs.ErrNotExist) || zombie(pid)
}

// zombie reports whether pid has exited and waits to be reaped, from /proc (false off Linux).
func zombie(pid int) bool {
	stat, readError := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if readError != nil {
		return false
	}
	_, rest, found := strings.Cut(string(stat), ") ")
	return found && strings.HasPrefix(rest, "Z")
}

// leaderGoneWriter keeps what the command writes, and once a whole line has come, the line the leader prints after
// starting its escaped descendant, it waits for the leader to exit and then cancels: ctx ends with the leader gone and
// only the escaped descendant holding the pipe. The buffer is a field, not embedded, so io.Copy finds no ReadFrom and
// every read comes through Write.
type leaderGoneWriter struct {
	output        bytes.Buffer
	command       *exec.Cmd
	cancelContext context.Context
	cancel        context.CancelFunc
	watch         sync.Once
}

// Write runs on Capture's read of stdout, which starts after the command does, so command.Process is set.
func (writer *leaderGoneWriter) Write(data []byte) (int, error) {
	written, writeError := writer.output.Write(data)
	if bytes.IndexByte(writer.output.Bytes(), '\n') >= 0 {
		writer.watch.Do(func() {
			go func() {
				for !leaderGone(writer.command) && writer.cancelContext.Err() == nil {
					time.Sleep(time.Millisecond)
				}
				writer.cancel()
			}()
		})
	}
	return written, writeError
}

// String is what the command wrote, read once Capture has returned.
func (writer *leaderGoneWriter) String() string {
	return writer.output.String()
}

// leaderGone reports whether the command this test started has exited: Capture has reaped it, or it is a zombie
// waiting for Capture's reap. Signal 0 delivers nothing, and os.Process answers ErrProcessDone once it is reaped.
func leaderGone(command *exec.Cmd) bool {
	return errors.Is(command.Process.Signal(syscall.Signal(0)), os.ErrProcessDone) || // ahra-signal: own-child
		zombie(command.Process.Pid)
}

// A descendant that left the group (setsid) can't be killed with it; ctx then ends the reads, with what was read and
// an error naming why. ctx ends once the leader has exited, so only the escaped descendant holds the pipe.
func TestCaptureEndsWithAWriterOutsideTheGroup(test *testing.T) {
	test.Parallel()
	cancelContext, cancel := context.WithCancel(test_deadline.Context(test))
	defer cancel()
	command := child("escaped")
	stdout := &leaderGoneWriter{command: command, cancelContext: cancelContext, cancel: cancel}
	captureError := CaptureTo(cancelContext, command, stdout, nil)
	// The escaped descendant sleeps for an hour unless it is killed here, by the pid its parent printed, which is a
	// process's own only above 1: 0 and -1 would signal this group and every process this user owns.
	printed := strings.TrimSpace(strings.TrimPrefix(stdout.String(), "parent "))
	if pid, parseError := strconv.Atoi(printed); parseError == nil && pid > 1 {
		defer func() {
			killError := syscall.Kill(pid, syscall.SIGKILL)
			if killError != nil && !errors.Is(killError, syscall.ESRCH) {
				test.Errorf("killing the escaped descendant %d: %v", pid, killError)
			}
		}()
	}
	if !errors.Is(captureError, context.Canceled) ||
		!strings.Contains(captureError.Error(), "outside its group") ||
		!strings.HasPrefix(stdout.String(), "parent ") {
		test.Fatalf("err %v, stdout %q", captureError, stdout.String())
	}
}

// Reads that finished as ctx ended are whole: with both ready, a bare select would pick ctx's branch half the time and
// name an outside writer for a run whose reads had ended, so a thousand tries catch it. Reads still open when ctx ends
// are closed and named.
func TestCaptureEndReadsFinishedAsCtxEnded(test *testing.T) {
	test.Parallel()
	cancelContext, cancel := context.WithCancel(context.Background())
	cancel()
	finished := make(chan struct{})
	close(finished)
	for try := range 1000 {
		if captureEndError := captureEnd(
			cancelContext,
			finished,
			func() bool { test.Fatal("ended reads that had finished"); return false },
		); captureEndError != nil {
			test.Fatalf("try %d: finished reads reported as held: %v", try, captureEndError)
		}
	}
	open := make(chan struct{})
	ended := false
	if captureEndError := captureEnd(
		cancelContext,
		open,
		func() bool { ended = true; return true },
	); !errors.Is(captureEndError, context.Canceled) || !ended {
		test.Fatalf("open reads at ctx's end: err %v, ended %t", captureEndError, ended)
	}
}

func TestCaptureReportsTheExit(test *testing.T) {
	test.Parallel()
	_, _, captureError := Capture(context.Background(), child("exit"))
	var exit *exec.ExitError
	if !errors.As(captureError, &exit) || exit.ExitCode() != 7 {
		test.Fatalf("wrong exit error: %v", captureError)
	}
}

// Both streams are read at once, so a command filling both pipes never blocks on the one not being read.
func TestCaptureReadsBothStreamsWhole(test *testing.T) {
	test.Parallel()
	stdout, stderr, captureError := Capture(context.Background(), child("large"))
	if captureError != nil || len(stdout) != 1<<20 || len(stderr) != 1<<20 {
		test.Fatalf(
			"err %v, %d stdout bytes, %d stderr bytes, want %d each",
			captureError,
			len(stdout),
			len(stderr),
			1<<20,
		)
	}
}

func TestCaptureRefusesConfiguredOutput(test *testing.T) {
	test.Parallel()
	command := child("finish")
	command.Stdout = &bytes.Buffer{}
	if _, _, captureError := Capture(
		context.Background(),
		command,
	); captureError == nil || !strings.Contains(captureError.Error(), "already configured") {
		test.Fatalf("configured output accepted: %v", captureError)
	}
}

// The context is cancelled at the child's first line, so the shell and the descendant it started are running then,
// however long the machine took to start them. Run returns once the last of them has let go of the output pipe: a
// descendant the cancellation left alive holds it for a minute and then says it outlived it, which is red. Mutant: the
// cancellation kills the shell alone.
func TestContextCancellationKillsProcessGroup(test *testing.T) {
	test.Parallel()
	cancelContext, cancel := context.WithCancel(test_deadline.Context(test))
	defer cancel()
	command := toolchain.CommandContextIn(
		cancelContext,
		"",
		"sh",
		"-c",
		"(sleep 60; echo outlived) & echo started; wait",
	)
	output := &firstLineWriter{first: cancel}
	command.Stdout = output
	runError := Run(command, Options{Unbounded: true})
	if runError == nil || !errors.Is(cancelContext.Err(), context.Canceled) {
		test.Fatalf("want cancelled child, got %v, context %v, output %q", runError, cancelContext.Err(), output)
	}
	if output.String() != "started\n" {
		test.Fatalf("the cancelled group wrote %q, want its first line alone", output)
	}
}

func TestUnboundedIgnoresGuardTimers(test *testing.T) {
	test.Parallel()
	output, combinedOutputError := CombinedOutput(
		child("finish"),
		Options{FirstOutput: time.Millisecond, Stall: time.Millisecond, Ceiling: time.Millisecond, Unbounded: true},
	)
	if combinedOutputError != nil || string(output) != "ready\ndone\n" {
		test.Fatalf("unbounded child: %v, %q", combinedOutputError, output)
	}
}

func TestStartedRegistersOnlySuccessfulStarts(test *testing.T) {
	test.Parallel()
	command := child("finish")
	registered := 0
	if runError := Run(command, Options{Unbounded: true, Started: func(pid int) {
		if command.Process == nil || command.Process.Pid != pid {
			test.Fatalf("registered %d before the child was available", pid)
		}
		registered = pid
	}}); runError != nil {
		test.Fatal(runError)
	}
	if registered <= 0 || registered != command.Process.Pid {
		test.Fatalf("registered pid %d, want %d", registered, command.Process.Pid)
	}
	missing := exec.Command(filepath.Join(test.TempDir(), "missing-child"))
	if runError := Run(
		missing,
		Options{Unbounded: true, Started: func(int) { test.Fatal("registered a child that did not start") }},
	); runError == nil {
		test.Fatal("missing child started")
	}
}
