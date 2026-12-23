package mutants

import "github.com/system-inc/steward-go/source/report"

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
