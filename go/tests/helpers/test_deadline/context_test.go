package test_deadline

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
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

func TestTheTeardownContextsDeadlineLeavesTheTeardown(test *testing.T) {
	test.Parallel()
	deadline := time.Now().Add(time.Hour)
	fake := &deadlinedTest{context: context.Background(), deadline: deadline, hasDeadline: true}
	teardownContext := Context(fake)
	got, ok := teardownContext.Deadline()
	if !ok || !got.Equal(deadline.Add(-Teardown)) {
		test.Fatalf(
			"Context's deadline is %v (%v), want %v, Teardown before %v",
			got,
			ok,
			deadline.Add(-Teardown),
			deadline,
		)
	}
	if len(fake.cleanups) != 1 {
		test.Fatalf("Context registered %d cleanups, want its cancel alone", len(fake.cleanups))
	}
	fake.cleanups[0]()
	if !errors.Is(teardownContext.Err(), context.Canceled) {
		test.Fatalf("after the test's cleanup the context reads %v, want it cancelled", teardownContext.Err())
	}
	test.Logf("deadline %v, the children's %v, cancelled at cleanup", deadline, got)
}

func TestTheTeardownContextWithoutADeadlineIsTheTestsOwn(test *testing.T) {
	test.Parallel()
	own, cancel := context.WithCancel(context.Background())
	fake := &deadlinedTest{context: own}
	if got := Context(fake); got != own || len(fake.cleanups) != 0 {
		test.Fatalf(
			"with no deadline Context gave %v and %d cleanups, want the test's own context and none",
			got,
			len(fake.cleanups),
		)
	}
	cancel()
}

// A binary run with -test.timeout 0 has no deadline, and its children run under the test's own context.
func TestTheTeardownContextFollowsThisBinarysDeadline(test *testing.T) {
	test.Parallel()
	deadline, ok := test.Deadline()
	if !ok {
		if got := Context(test); got != test.Context() {
			test.Fatalf("with no deadline Context gave %v, want the test's own context", got)
		}
		test.Log("no deadline: the children run under the test's own context")
		return
	}
	got, ok := Context(test).Deadline()
	if !ok || !got.Equal(deadline.Add(-Teardown)) {
		test.Fatalf(
			"Context's deadline is %v (%v), want %v, Teardown before the binary's %v",
			got,
			ok,
			deadline.Add(-Teardown),
			deadline,
		)
	}
	test.Logf("the binary's deadline %v, the children's %v", deadline, got)
}

// A child test binary's alarm is the teardown context's end, read at the moment ChildTimeout asks: the time it gives,
// from any instant the call could have read the clock, lands exactly there. A fixed clock in its place turned a loaded
// box's slow child red for the box's reason (#q89xaef).
func TestTheChildTimeoutEndsWhenTheTeardownContextDoes(test *testing.T) {
	test.Parallel()
	deadline := time.Now().Add(time.Hour)
	before := time.Now()
	arguments := ChildTimeout(&deadlinedTest{context: context.Background(), deadline: deadline, hasDeadline: true})
	after := time.Now()
	value, found := strings.CutPrefix(strings.Join(arguments, " "), "-test.timeout=")
	if len(arguments) != 1 || !found {
		test.Fatalf("want one -test.timeout flag, got %q", arguments)
	}
	child, parseDurationError := time.ParseDuration(value)
	if parseDurationError != nil {
		test.Fatal(parseDurationError)
	}
	ends := deadline.Add(-Teardown)
	if before.Add(child).After(ends) || after.Add(child).Before(ends) {
		test.Fatalf(
			"the child's %v, read between %v and %v, doesn't end at the teardown context's %v",
			child,
			before,
			after,
			ends,
		)
	}
	test.Logf("deadline %v, the child's alarm %v from the call", deadline, child)
}

// With no deadline the child gets no flag and runs unbounded, as its parent does; with less than a second left before
// the teardown it gets a second, never the zero a test binary reads as no deadline.
func TestTheChildTimeoutWithoutADeadlineOrTimeIsNoneOrASecond(test *testing.T) {
	test.Parallel()
	if arguments := ChildTimeout(&deadlinedTest{context: context.Background()}); arguments != nil {
		test.Fatalf("with no deadline ChildTimeout gave %q, want no flag", arguments)
	}
	spent := &deadlinedTest{context: context.Background(), deadline: time.Now().Add(Teardown), hasDeadline: true}
	if arguments := ChildTimeout(spent); len(arguments) != 1 || arguments[0] != "-test.timeout=1s" {
		test.Fatalf("with the teardown already reached ChildTimeout gave %q, want -test.timeout=1s", arguments)
	}
}
