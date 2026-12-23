package mutants

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"
)

// RowsAtOnceVariable bounds how many rows run side by side, a count of 1 or more. Unset, the machine's room does
// (rowsWithRoom).
const RowsAtOnceVariable = "ADAMIC_MUTANTS_AT_ONCE"

// coresARow is how many of the machine's cores each row that runs beside others has. A row is mostly one program at a
// time, an adapter's nearly all of it, but a Go test's build spreads over what it finds.
const coresARow = 8

// namesARow is how many new files and folders each row that runs beside others may make. A job's scratch may hold a
// million, and an adapter's row makes about 107,000, its checkout and the TypeScript tree it adapts.
const namesARow = 150_000

// settlingCall is what a Run command that builds products holds. Settling takes every core and more than half of a
// merge machine's memory by itself, so such a row runs alone.
const settlingCall = "sandboxed_products"

// outcome is how one row ended: its red, nil when the mutant holds, or why it couldn't be judged here.
type outcome struct {
	red     *report.Finding
	failure error
}

// isDoubted says a busy machine could have made the outcome: the run failed on something other than its own test, or
// couldn't be judged. A run that passed, or was red on its own test, or a patch that doesn't apply, is no slower
// machine's doing.
func (ended outcome) isDoubted() bool {
	return ended.failure != nil || ended.red != nil && ended.red.Rule == redOnAnotherTest
}

// rowsWithRoom is how many rows a machine has room for side by side, at least one: one for each coresARow of its cores,
// and no more than its file system has free names for, namesARow each. held is how many names it can hold in all, 0 for
// a file system that counts none, which bounds nothing.
func rowsWithRoom(cores int, free uint64, held uint64) int {
	rows := cores / coresARow
	if held > 0 {
		rows = min(rows, int(min(free/namesARow, uint64(cores))))
	}
	return max(1, rows)
}

// rowsAtOnce is how many rows run side by side: RowsAtOnceVariable's count, or as many as this process's cores and the
// temporary directory's file system have room for (rowsWithRoom). A count that isn't one is a refusal.
func rowsAtOnce(stepContext *steward.Context) (int, error) {
	given, isSet := stepContext.Variable(RowsAtOnceVariable)
	if !isSet || given == "" {
		var system syscall.Statfs_t
		if statError := syscall.Statfs(os.TempDir(), &system); statError != nil {
			return 0, steward.Refuse(fmt.Sprintf("the room in %s for the mutants' checkouts can't be read: %v",
				os.TempDir(), statError))
		}
		return rowsWithRoom(runtime.GOMAXPROCS(0), system.Ffree, system.Files), nil
	}
	count, parseError := strconv.Atoi(given)
	if parseError != nil || count < 1 {
		return 0, steward.Refuse(fmt.Sprintf("%s is %q, and says how many mutants run side by side: 1 or more",
			RowsAtOnceVariable, given))
	}
	return count, nil
}

// endRows runs every row and answers how each ended, in the rows' order, whatever order they end in: first those that
// can share the machine, atOnce side by side, then alone, one after another, each that settles products and each whose
// outcome beside the others is doubted, whose outcome alone is the one that counts. So a row is never red, nor left
// unjudged, only because the machine was busy. It stops at the first row that can't be judged alone, and when the step
// is ended: the rows it didn't reach then have no red.
func endRows(stepContext *steward.Context, rows []row, atOnce int, run func(index int) outcome) []outcome {
	outcomes := make([]outcome, len(rows))
	var together []int
	alone := map[int]bool{}
	for index, each := range rows {
		if atOnce == 1 || strings.Contains(each.run, settlingCall) {
			alone[index] = true
			continue
		}
		together = append(together, index)
	}
	room := make(chan struct{}, atOnce)
	var group sync.WaitGroup
	for _, index := range together {
		room <- struct{}{}
		if stepContext.Err() != nil {
			<-room
			break
		}
		group.Go(func() {
			defer func() { <-room }()
			outcomes[index] = run(index)
		})
	}
	group.Wait()
	for index, each := range rows {
		if stepContext.Err() != nil {
			break
		}
		if !alone[index] {
			if len(together) == 1 || !outcomes[index].isDoubted() {
				if outcomes[index].failure != nil {
					break
				}
				continue
			}
			said(stepContext, each, "not held beside the others, so it runs again alone")
		}
		outcomes[index] = run(index)
		if outcomes[index].failure != nil {
			break
		}
	}
	return outcomes
}
