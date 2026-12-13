package lane

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// shardLimitChildVariable marks the run of this package's test binary TestShardLimitHoldsTheLinesBudgetUnderADeadline
// starts under a go test deadline of its own, so the test checks the limit there rather than starting another.
const shardLimitChildVariable = "ADAMIC_LANE_SHARD_LIMIT_CHILD"

// A shard's run ends at its test's deadline or lineShardBudget from now, whichever is sooner, its limit that less the
// teardown margin, so under the line's 3-hour -test.timeout and a plain go test's 10 minutes alike it holds today's
// 55 s; with no deadline, as the whole-suite run has, it has no end and no limit of its own; a deadline that leaves no
// time is an error. Mutants: the deadline check dropped (every row with a deadline reads 0); lineShardBudget dropped
// (the line's row reads 10795.0).
func TestShardLimitIsTheLinesBudgetOrNoneWithNoDeadline(test *testing.T) {
	test.Parallel()
	now := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	for _, row := range []struct {
		name     string
		deadline time.Duration
		bounded  bool
		want     string
		refused  bool
	}{
		{name: "no deadline", want: "0"},
		{name: "the line's 3-hour deadline", deadline: 3 * time.Hour, bounded: true, want: "50.0"},
		{name: "a plain go test's 10 minutes", deadline: 10 * time.Minute, bounded: true, want: "50.0"},
		{name: "a deadline sooner than the budget", deadline: 20 * time.Second, bounded: true, want: "15.0"},
		{name: "a deadline past teardown", deadline: 3 * time.Second, bounded: true, refused: true},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			childContext := context.Background()
			if row.bounded {
				deadlined, cancel := context.WithDeadline(childContext, now.Add(row.deadline))
				test.Cleanup(cancel)
				childContext = deadlined
			}
			end, limit, limitError := shardLimit(childContext, now)
			if row.refused {
				if limitError == nil {
					test.Errorf("the limit is %q, want an error saying the deadline leaves no time", limit)
				}
				return
			}
			if limitError != nil || limit != row.want {
				test.Errorf("the limit is %q (%v), want %q", limit, limitError, row.want)
			}
			if row.bounded == end.IsZero() {
				test.Errorf("the run ends at %v, want an end exactly when the test has a deadline", end)
			}
		})
	}
}

// Run as the line runs a unit, under a go test deadline of its own (a 3-hour -test.timeout, as adamic-loom's runner
// hands a unit's test binary), the shard gets a positive limit that ends no later than the test's deadline less the
// teardown margin, and no later than today's budget less it. The test starts this package's test binary again with that
// timeout and holds the limit there, since its own run may have none, as the whole-suite run doesn't. Mutant: the
// deadline check dropped (the child reads 0).
func TestShardLimitHoldsTheLinesBudgetUnderADeadline(test *testing.T) {
	test.Parallel()
	if os.Getenv(shardLimitChildVariable) == "1" {
		deadline, bounded := test.Deadline()
		if !bounded {
			test.Fatal("the child run has no go test deadline, so it checks nothing")
		}
		now := time.Now()
		_, limit, limitError := shardLimit(test_deadline.Context(test), now)
		if limitError != nil {
			test.Fatal(limitError)
		}
		seconds, parseError := strconv.ParseFloat(limit, 64)
		latest := min(deadline.Sub(now), lineShardBudget) - shardTeardown
		if parseError != nil || seconds <= 0 || seconds > latest.Seconds() {
			test.Fatalf("under a deadline %v away the shard's limit is %q, want positive and at most %.1f",
				deadline.Sub(now).Round(time.Second), limit, latest.Seconds())
		}
		return
	}
	only := "-test.run=^TestShardLimitHoldsTheLinesBudgetUnderADeadline$"
	command := exec.CommandContext(test.Context(), os.Args[0], only, "-test.timeout=3h0m0s", "-test.count=1", "-test.v")
	command.Env = append(os.Environ(), shardLimitChildVariable+"=1")
	output, runError := command.CombinedOutput()
	passed := "--- PASS: TestShardLimitHoldsTheLinesBudgetUnderADeadline"
	if runError != nil || !strings.Contains(string(output), passed) {
		test.Errorf("the run under a 3-hour deadline didn't hold the shard's limit (%v):\n%s", runError, output)
	}
}
