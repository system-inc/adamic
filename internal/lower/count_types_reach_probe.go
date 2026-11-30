package lower

// A probe, never for main (#wavembw, wall 10 head 2's equality hook on tsc's first link, Performance's ask 1): with
// ADAMIC_W10_EQUALITY=1, countTypeReachCompare holds every rule 3 row and 200 rule 2 rows to the whole matrix, and
// each run of countTypeTargets prints a W10E line of what it did and what the comparison found.

import (
	"fmt"
	"os"
	"sync/atomic"
	"time"

	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// countTypeReachProbeOn is whether the probe runs, read once.
var countTypeReachProbeOn = os.Getenv("ADAMIC_W10_EQUALITY") == "1"

// countTypeReachProbeFailures counts the comparison's failures, the first 40 of which it prints.
var countTypeReachProbeFailures atomic.Int64

// countTypeReachProbeRuns numbers each run of countTypeTargets the probe saw.
var countTypeReachProbeRuns atomic.Int64

func init() {
	if !countTypeReachProbeOn {
		return
	}
	countTypeClassesTally.Store(&countTypeClassesCounts{})
	countTypeReachCompare.Store(&countTypeReachComparison{known: 200, failed: func(failure string) {
		if countTypeReachProbeFailures.Add(1) <= 40 {
			fmt.Fprintln(os.Stderr, "W10E FAIL "+failure)
		}
	}})
}

// countTypeTargetsProbed is countTypeTargets, timed, with a W10E line after it when the probe runs.
func (l *lowering) countTypeTargetsProbed(types map[int]*checker.Type) error {
	if !countTypeReachProbeOn {
		return l.countTypeTargets(types)
	}
	tally := countTypeClassesTally.Load()
	asksBefore, pairsBefore, prunedBefore := tally.asks.Load(), tally.pairs.Load(), tally.pruned.Load()
	comparison := countTypeReachCompare.Load()
	comparedBefore, filteredBefore := comparison.compared.Load(), comparison.filtered.Load()
	start := time.Now()
	err := l.countTypeTargets(types)
	seconds := time.Since(start).Seconds()
	run := countTypeReachProbeRuns.Add(1)
	stop := "none"
	if err != nil {
		stop = err.Error()
		if len(stop) > 160 {
			stop = stop[:160]
		}
	}
	overflow := l.firstLinkOverflowNow() != ""
	fmt.Fprintf(os.Stderr, "W10E run %d targets %d uncalled %d rows %d asks %d pairs %d pruned %d seconds %.3f compared %d filtered %d failures %d budget spent after %t stop %q\n",
		run, len(types), len(l.uncalledCountTargets), len(l.result.FunctionTypeTargets), tally.asks.Load()-asksBefore, tally.pairs.Load()-pairsBefore, tally.pruned.Load()-prunedBefore, seconds,
		comparison.compared.Load()-comparedBefore, comparison.filtered.Load()-filteredBefore, countTypeReachProbeFailures.Load(), overflow, stop)
	return err
}

// countTypeReachProbeEnd times checkCountTargetsCalled when the probe runs: its deferred call prints the seconds.
func countTypeReachProbeEnd() func() {
	if !countTypeReachProbeOn {
		return func() {}
	}
	start := time.Now()
	return func() { fmt.Fprintf(os.Stderr, "W10E end check seconds %.3f\n", time.Since(start).Seconds()) }
}
