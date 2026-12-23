package receipts

import (
	"fmt"

	"github.com/system-inc/adamic/go/command/steward/audit_reads"
)

// NotWhole is why no run of trace gets a receipt, as audit_reads' reader tells it: whatever the tracer lost, whatever
// the trace leaves unsaid, each line no reader knows and each path of the tree at root a thread nobody placed reached.
// It is false when the trace is whole.
func NotWhole(trace audit_reads.Trace, root string) (Refusal, bool) {
	said := append(append([]string{}, trace.Losses...), trace.Doubts...)
	for _, line := range trace.Unread {
		said = append(said, fmt.Sprintf("line %d can't be read: %.120q", line.Number, line.Text))
	}
	for _, read := range trace.Unplaced {
		if _, isInside := within(read.Path, root); isInside {
			said = append(said, fmt.Sprintf("thread %d, which nothing placed, reached %s", read.Pid, read.Path))
		}
	}
	if len(said) == 0 {
		return Refusal{}, false
	}
	return Refusal{Rule: RuleNotWhole, Path: said[0], Paths: len(said)}, true
}
