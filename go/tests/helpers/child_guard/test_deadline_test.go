package child_guard

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// deadlinedTest stands in for a *testing.T whose deadline the test hands it: hasDeadline false is a binary run with
// -test.timeout 0.
type deadlinedTest struct {
	context     context.Context
	deadline    time.Time
	hasDeadline bool
	cleanups    []func()
}

func (fake *deadlinedTest) Context() context.Context { return fake.context }

func (fake *deadlinedTest) Deadline() (time.Time, bool) { return fake.deadline, fake.hasDeadline }

func (fake *deadlinedTest) Cleanup(cleanup func()) { fake.cleanups = append(fake.cleanups, cleanup) }

// The context test_deadline.Context hands Capture is what ends a child: cancelled as the test's cleanup cancels it,
// with the test's own context still live, it kills the child's group. The child says it has started on a pipe of its
// own and then waits on a background sleep, so only the kill can end it, and the test waits on that line, never on a
// clock.
func TestTheTeardownContextsCancelKillsTheChildsGroup(test *testing.T) {
	test.Parallel()
	fake := &deadlinedTest{context: context.Background(), deadline: time.Now().Add(time.Hour), hasDeadline: true}
	teardownContext := test_deadline.Context(fake)
	started, startedWriter, pipeError := os.Pipe()
	if pipeError != nil {
		test.Fatal(pipeError)
	}
	command := toolchain.CommandContextIn(teardownContext, "", "sh", "-c", "sleep 60 & echo started >&3; wait")
	command.ExtraFiles = []*os.File{startedWriter}
	done := make(chan error, 1)
	go func() {
		_, _, captureError := Capture(teardownContext, command)
		done <- captureError
	}()
	said := make(chan string, 1)
	go func() {
		line := make([]byte, len("started\n"))
		// Ignored: a short read is a child that never said it started, which the line itself shows.
		read, _ := io.ReadFull(started, line)
		said <- string(line[:read])
	}()
	select {
	case line := <-said:
		if line != "started\n" {
			test.Fatalf("the child never said it started: %q", line)
		}
	case captureError := <-done:
		test.Fatalf("the child ended before it said it started: %v", captureError)
	}
	fake.cleanups[0]()
	captureError := <-done
	// The write end is Capture's to hand the child until Capture returns: the child's line says the child has its copy,
	// and orders nothing in this process.
	if closeError := errors.Join(startedWriter.Close(), started.Close()); closeError != nil {
		test.Errorf("closing the started pipe: %v", closeError)
	}
	var exited *exec.ExitError
	if !errors.As(captureError, &exited) {
		test.Fatalf("the cancelled child ended with %v, want it killed", captureError)
	}
	if status, isStatus := exited.Sys().(syscall.WaitStatus); !isStatus || status.Signal() != syscall.SIGKILL {
		test.Fatalf("the cancelled child ended with %v, want it killed by a kill signal", captureError)
	}
	test.Logf("cancelled at cleanup, the child's group was killed: %v", captureError)
}
