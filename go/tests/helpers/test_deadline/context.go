// Package test_deadline gives a test's children a context that ends before go test's alarm does. It launches nothing,
// so a declared launcher's test can import it without an allow-launch line (#vrtg2dq).
package test_deadline

import (
	"context"
	"time"
)

// Teardown is what Context leaves of a test's deadline: the time to kill a child's process group and report the test's
// failure before go test's alarm ends the binary. It is cleanup before the alarm and never judges the box: a child that
// ends sooner passes however close to the deadline it ran.
const Teardown = 5 * time.Second

// Deadlined is what Context reads of a test, which *testing.T gives: its context, the deadline -test.timeout set for
// the binary, and a cleanup to cancel what it made.
type Deadlined interface {
	Context() context.Context
	Deadline() (time.Time, bool)
	Cleanup(func())
}

// Context is test's context, ended Teardown before the deadline -test.timeout gave the binary, so a child run under it
// through child_guard.Capture or CaptureTo has its process group killed while this process still runs. go test's alarm
// panics and exits the binary without cancelling anything, and a child it started would outlive it. With no deadline it
// is test.Context() alone.
func Context(test Deadlined) context.Context {
	deadline, ok := test.Deadline()
	if !ok {
		return test.Context()
	}
	teardownContext, cancel := context.WithDeadline(test.Context(), deadline.Add(-Teardown))
	test.Cleanup(cancel)
	return teardownContext
}

// ChildTimeout is the -test.timeout for a child test binary this test runs under Context: the time left until Context
// ends, so the child's own Context kills its children's groups Teardown before this test kills the child's, and the
// child's alarm comes no later than that kill. A fixed clock in its place is a guess at the slowest box (#q89xaef).
// With no deadline it is no flag, and the child runs unbounded as this test does. Less than a second left gives a
// second, never a zero, which the child would read as no deadline at all.
func ChildTimeout(test Deadlined) []string {
	deadline, ok := test.Deadline()
	if !ok {
		return nil
	}
	remaining := max(time.Until(deadline.Add(-Teardown)), time.Second)
	return []string{"-test.timeout=" + remaining.String()}
}
