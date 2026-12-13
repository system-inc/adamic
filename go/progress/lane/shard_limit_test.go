package lane

import (
	"context"
	"strconv"
	"testing"
	"time"
)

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

// Under a deadline as the line hands a unit (a 3-hour -test.timeout, adamic-loom's runner) and as a plain go test has
// (10 minutes), read from the clock as runManifestShard reads it, the shard gets a positive limit no later than the
// deadline or lineShardBudget from now, whichever is sooner, less the teardown margin: the line's shards stay as bound
// as they were. test_deadline's own tests hold that its Context carries go test's deadline, less its Teardown
// (TestTheTeardownContextFollowsThisBinarysDeadline). Mutant: the deadline check dropped (the limit reads 0).
func TestShardLimitHoldsTheLinesBudgetUnderADeadline(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name     string
		deadline time.Duration
	}{
		{name: "the line's 3-hour deadline", deadline: 3 * time.Hour},
		{name: "a plain go test's 10 minutes", deadline: 10 * time.Minute},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			now := time.Now()
			deadlined, cancel := context.WithDeadline(context.Background(), now.Add(row.deadline))
			test.Cleanup(cancel)
			end, limit, limitError := shardLimit(deadlined, now)
			if limitError != nil {
				test.Fatal(limitError)
			}
			seconds, parseError := strconv.ParseFloat(limit, 64)
			latest := min(row.deadline, lineShardBudget) - shardTeardown
			if parseError != nil || seconds <= 0 || seconds > latest.Seconds() {
				test.Errorf("under a deadline %v away the shard's limit is %q, want positive and at most %.1f",
					row.deadline, limit, latest.Seconds())
			}
			if end.IsZero() || end.After(now.Add(min(row.deadline, lineShardBudget))) {
				test.Errorf("under a deadline %v away the shard's run ends at %v, want no later than %v", row.deadline,
					end, now.Add(min(row.deadline, lineShardBudget)))
			}
		})
	}
}
