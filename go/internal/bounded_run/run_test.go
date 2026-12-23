package bounded_run

import (
	"context"
	"errors"
	"github.com/system-inc/adamic/go/internal/bounded_run/test_fixture"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Not parallel: these proofs install a process-wide readiness clock.
func TestDeadlineKillsGrandchild(test *testing.T) {
	child, heartbeat := test_fixture.Tree(test, "fake-node")
	factory, ready := test_fixture.ReadyContext(test, heartbeat)
	installReadyClock(test, factory)
	command, release := Command(200*time.Millisecond, child)
	defer release()
	done := make(chan error, 1)
	go func() { _, combinedOutputError := command.CombinedOutput(); done <- combinedOutputError }()
	start := test_fixture.WaitStarted(test, ready)
	waitReadyResultError := waitReadyResult(test, done)
	if waitReadyResultError == nil {
		test.Fatal("hung child passed")
	}
	test_fixture.AssertStopped(test, start, heartbeat, waitReadyResultError.Error(), child)
}

// Not parallel: replaces the process-wide WithTimeout readiness clock.
func TestExitedLeaderClosesDescendantPipes(test *testing.T) {
	child, heartbeat := test_fixture.Tree(test, "fake-clang")
	factory, ready := test_fixture.ReadyContext(test, heartbeat)
	installReadyClock(test, factory)
	// The pipes' own deadline, WaitDelay after the leader exits, is what has to end this run, so the command's is far
	// past it however slowly a busy machine gets the leader to its exit.
	command, release := Command(
		5*time.Minute,
		"/bin/sh",
		"-c",
		`"$1" & while [ ! -s "$2.ready" ]; do sleep .01; done; exit 0`,
		"child",
		child,
		heartbeat,
	)
	defer release()
	done := make(chan error, 1)
	go func() { _, combinedOutputError := command.CombinedOutput(); done <- combinedOutputError }()
	start := test_fixture.WaitStarted(test, ready)
	waitReadyResultError := waitReadyResult(test, done)
	if !errors.Is(waitReadyResultError, exec.ErrWaitDelay) ||
		!strings.Contains(waitReadyResultError.Error(), "deadline") {
		test.Fatalf("pipe deadline missing: %v", waitReadyResultError)
	}
	test_fixture.AssertStopped(test, start, heartbeat, waitReadyResultError.Error(), "/bin/sh")
}

type blockedWriter struct{ release, entered chan struct{} }

func (writer blockedWriter) Write(data []byte) (int, error) {
	close(writer.entered)
	<-writer.release
	return len(data), nil
}

// Not parallel: replaces the process-wide WithTimeout readiness clock.
func TestWaitCannotHangInOutputWriter(test *testing.T) {
	writer := blockedWriter{make(chan struct{}), make(chan struct{})}
	factory, ready := test_fixture.ContextWhenReady(test, func() bool {
		select {
		case <-writer.entered:
			return true
		default:
			return false
		}
	})
	installReadyClock(test, factory)
	defer close(writer.release)
	command, release := Command(100*time.Millisecond, "/bin/sh", "-c", "echo output")
	defer release()
	command.Stdout = writer
	done := make(chan error, 1)
	go func() { done <- command.Run() }()
	start := test_fixture.WaitStarted(test, ready)
	// Waited on until it returns or test_deadline's teardown comes before go test's alarm: a reap that never ends is
	// red here. The writer stays blocked until this test's deferred release, so a run that returns at all, with the
	// deadline's error, was bounded by the command's own deadline and reap grace, not by the writer.
	var runError error
	select {
	case runError = <-done:
	case <-test_deadline.Context(test).Done():
		test.Fatal("reaping was still waiting at the test's deadline")
	}
	if runError == nil || !strings.Contains(runError.Error(), "deadline") {
		test.Fatalf("reaping lost the deadline: %v", runError)
	}
	test.Logf("blocked writer bounded in %.3fs", time.Since(start).Seconds())
}

func installReadyClock(
	test *testing.T,
	factory func(context.Context, time.Duration) (context.Context, context.CancelFunc),
) {
	test.Helper()
	previous := WithTimeout
	WithTimeout = factory
	test.Cleanup(func() { WithTimeout = previous })
}

// waitReadyResult is the ready child's result, waited on until it stops or test_deadline's teardown comes before go
// test's alarm, which is red.
func waitReadyResult(test *testing.T, done <-chan error) error {
	test.Helper()
	select {
	case resultError := <-done:
		return resultError
	case <-test_deadline.Context(test).Done():
		test.Fatal("ready child did not stop by the test's deadline")
		return nil
	}
}

// Not parallel: replaces the process-wide WithTimeout readiness clock.
func TestReadyDeadlineStartsAfterGrandchild(test *testing.T) {
	child, heartbeat := test_fixture.Tree(test, "delayed-grandchild", 650*time.Millisecond)
	factory, ready := test_fixture.ReadyContext(test, heartbeat)
	installReadyClock(test, factory)
	start := time.Now()
	command, release := Command(200*time.Millisecond, child)
	defer release()
	done := make(chan error, 1)
	go func() { _, combinedOutputError := command.CombinedOutput(); done <- combinedOutputError }()
	var armed time.Time
	var combinedOutputError error
	select {
	case armed = <-ready:
		combinedOutputError = waitReadyResult(test, done)
	case combinedOutputError = <-done:
		select {
		case armed = <-ready:
		default:
			test.Fatalf("child terminated before grandchild readiness: %v", combinedOutputError)
		}
	case <-test_deadline.Context(test).Done():
		test.Fatal("child startup did not finish by the test's deadline")
	}
	if armed.Before(start.Add(650 * time.Millisecond)) {
		test.Fatal("execution clock armed before delayed grandchild")
	}

	if !errors.Is(combinedOutputError, context.DeadlineExceeded) {
		test.Fatal("execution deadline cause lost", combinedOutputError)
	}
	test_fixture.AssertStopped(test, armed, heartbeat, combinedOutputError.Error(), child)
}

// Not parallel: changes process-wide ADAMIC_CHILD_DEADLINE.
func TestCommandDefaultDeadlineIncludesStartup(test *testing.T) {
	test.Setenv("ADAMIC_CHILD_DEADLINE", "")
	before := time.Now()
	command, release := Command(time.Second, "/bin/sh", "-c", "exit 0")
	defer release()
	after := time.Now()
	deadline, ok := command.context.Deadline()
	if !ok || deadline.Before(before.Add(time.Second)) || deadline.After(after.Add(time.Second)) {
		test.Fatal("production deadline no longer starts at construction", deadline)
	}
}
