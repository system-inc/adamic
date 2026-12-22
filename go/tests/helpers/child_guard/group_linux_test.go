package child_guard

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// reapWatch signals as killGroup does, and notes for each signal whether the leader was already reaped then. It asks
// the kernel rather than the group: waitid on a reaped child fails with `ECHILD`. A signal after the reap is noted and
// not sent, since the id may already lead another group.
type reapWatch struct {
	sync.Mutex
	afterReap []bool
}

func (watch *reapWatch) signal(leader int) {
	reaped := errors.Is(waitid(leader, syscall.WEXITED|syscall.WNOWAIT|syscall.WNOHANG), syscall.ECHILD)
	watch.Lock()
	watch.afterReap = append(watch.afterReap, reaped)
	watch.Unlock()
	if !reaped {
		killGroup(leader)
	}
}

// kills returns each signal so far, true where it came after the reap.
func (watch *reapWatch) kills() []bool {
	watch.Lock()
	defer watch.Unlock()
	return append([]bool(nil), watch.afterReap...)
}

// The group is killed once the leader exits, before it is reaped, and never after: the kill still reaches the
// descendant the leader left, and none lands once the leader's pid is free for another process to take.
func TestCaptureSignalsTheGroupOnlyBeforeTheReap(test *testing.T) {
	test.Parallel()
	var watch reapWatch
	var stdout strings.Builder
	if captureToError := captureTo(
		test_deadline.Context(test),
		child("descendant"),
		[]io.Writer{&stdout, nil},
		watch.signal,
	); captureToError != nil || !strings.HasPrefix(stdout.String(), "parent ") {
		test.Fatalf("err %v, stdout %q", captureToError, stdout.String())
	}
	if kills := watch.kills(); len(kills) != 1 || kills[0] {
		test.Fatalf("signals, true where after the reap: %v, want one before it", kills)
	}
}

// ctx's kill and the reap share one lock, so ctx ending while the leader runs, as it exits, or after it is reaped never
// signals the group after the reap.
func TestCaptureCancelSignalsTheGroupOnlyBeforeTheReap(test *testing.T) {
	test.Parallel()
	// The leader writes one line and then sleeps for an hour, and ctx ends at that line, so the leader runs then.
	cancelContext, cancel := context.WithCancel(test_deadline.Context(test))
	defer cancel()
	var watch reapWatch
	captureToError := captureTo(
		cancelContext,
		child("stall"),
		[]io.Writer{nil, &firstLineWriter{first: cancel}},
		watch.signal,
	)
	var exit *exec.ExitError
	if !errors.As(captureToError, &exit) {
		test.Fatalf("a running leader at ctx's end: err %v, want its kill's exit", captureToError)
	}
	// ctx's kill while the leader runs, then the kill of what it left.
	if kills := watch.kills(); len(kills) != 2 || kills[0] || kills[1] {
		test.Fatalf("signals, true where after the reap: %v, want two before it", kills)
	}
	// ctx ending around the leader's exit, at steps across a short child's life, races its kill with the reap.
	for step := range 20 {
		timeoutContext, cancel := context.WithTimeout(context.Background(), time.Duration(step)*10*time.Millisecond)
		var watch reapWatch
		// Ignored: the short child finishing, its kill's exit and ctx ending the reads are each a right end here,
		// varying with the step; what this loop holds is when the group was signalled, which watch keeps.
		captureTo(timeoutContext, child("finish"), []io.Writer{nil, nil}, watch.signal)
		cancel()
		// A kill started as stop() ran has finished by the time captureTo returns, so watch holds every signal it
		// sent; it must have found the leader reaped and done nothing.
		for _, afterReap := range watch.kills() {
			if afterReap {
				test.Fatalf("ctx ending after %dms: signalled the group after the reap: %v", step*10, watch.kills())
			}
		}
	}
}
