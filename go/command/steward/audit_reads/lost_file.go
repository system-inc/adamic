package audit_reads

import (
	"bufio"
	"fmt"
	"io"
	"strings"
)

// mostLostLine is the longest line of a lost file the reader takes, past any reason the tracer writes.
const mostLostLine = 1 << 20

// ReadLost reads the lost file Loom's BPF tracer writes beside a trace that lost anything (adamic-loom's
// ebpftrace.Lost.Record): one reason a line, each a cause the probe counted, such as `the ring buffer had no room for
// 12 records`, or a symptom downstream of one, or a call of the test's the trace declined. Every reason is a loss, the
// declined ones too, since a read the trace doesn't hold is one the audit can't hold to a key; the losses are the count
// of reasons, then each one. A file that holds none is nothing lost, as the tracer writes none for a trace that lost
// nothing. An error is a file that doesn't read, which the caller says rather than read as clean.
func ReadLost(lost io.Reader) ([]string, error) {
	reasons := []string{}
	scanner := bufio.NewScanner(lost)
	scanner.Buffer(nil, mostLostLine)
	for scanner.Scan() {
		if reason := strings.TrimSpace(scanner.Text()); reason != "" {
			reasons = append(reasons, reason)
		}
	}
	if scanError := scanner.Err(); scanError != nil {
		return nil, scanError
	}
	if len(reasons) == 0 {
		return nil, nil
	}
	losses := []string{fmt.Sprintf(
		"the tracer's lost file holds %d reasons it lost records, so the trace clears no unit",
		len(reasons),
	)}
	for _, reason := range reasons {
		losses = append(losses, "the tracer lost: "+reason)
	}
	return losses, nil
}
