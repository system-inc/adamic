package oracles

import (
	"context"
	"fmt"
	"io"
	"os"
	"sync"
	"syscall"
	"time"
)

type preflightProductBudget struct {
	label           string
	limit           time.Duration
	deadlineContext context.Context
	cancel          context.CancelFunc
	timer           *time.Timer
	groups          sync.Map
	// stderr is where cooked says why it ends the process.
	stderr io.Writer
}

func (budget *preflightProductBudget) cooked() {
	budget.cancel()
	budget.groups.Range(func(key, _ any) bool {
		processId, isProcessId := key.(int)
		if !isProcessId {
			// Invariant: preflightGo's Started stores each group under its int process ID, the map's only keys.
			panic(fmt.Sprintf("the preflight budget holds a group under a %T", key))
		}
		if processId <= 1 {
			// Invariant: a stored group is a child this run started, never this process's own group or every process.
			panic(fmt.Sprintf("the preflight budget holds process ID %d, which names no child group", processId))
		}
		// Ignored: the process exits below either way, and a group that already ended answers `ESRCH`.
		syscall.Kill(-processId, syscall.SIGKILL)
		return true
	})
	// Ignored: the process exits on the next line whether or not this reached stderr.
	fmt.Fprintf(budget.stderr, "cooked: %s exceeded %.0fs hard deadline\n", budget.label, budget.limit.Seconds())
	os.Exit(124)
}

func (budget *preflightProductBudget) close() { budget.timer.Stop(); budget.cancel() }
