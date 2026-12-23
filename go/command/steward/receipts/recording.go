package receipts

import (
	"bufio"
	"io"
	"strings"

	"github.com/system-inc/adamic/go/compiler/build_cache"
)

// A Recording is one trace of tests: each test binary's run, and every path any process wrote, the go command's own
// among them, by the program that did. It says nothing of whether the trace is whole, which audit_reads' reader of the
// same trace does (its doubts, losses, and unread and unplaced lines).
//
// It differs from that reader in what it keeps. An audit asks which files a key leaves out, so it drops a call that
// failed. Here a look that found nothing is as much a question as one that found a file.
type Recording struct {
	Runs  []*Run
	Wrote map[string]string
}

// ReadRecording reads trace, in the format audit_reads.ReadTrace reads. linkAt says what the link at a path holds, for
// one no run made (Job.LinkAt). An error is a trace that can't be read at all.
func ReadRecording(trace io.Reader, linkAt func(name string) (string, bool)) (Recording, error) {
	reader := &recordingReader{
		recording:  Recording{Wrote: map[string]string{}},
		threads:    map[int]*process{},
		waiting:    map[int][]build_cache.TraceLine{},
		justOpened: map[int]descriptor{},
		links:      map[string]string{},
		linkAt:     linkAt,
	}
	lines := build_cache.NewTraceReader()
	scanner := bufio.NewScanner(trace)
	scanner.Buffer(make([]byte, 1<<20), 1<<26)
	for scanner.Scan() {
		if strings.TrimSpace(scanner.Text()) == "" {
			continue
		}
		line := lines.Line(scanner.Text())
		switch line.Kind {
		case build_cache.TraceEnded:
			// A pid given out again is placed again by the fork that makes it.
			delete(reader.threads, line.Pid)
		case build_cache.TraceCalled:
			reader.take(line)
		}
	}
	return reader.recording, scanner.Err()
}

// note adds name to the paths written, by the first program that wrote it.
func (recording Recording) note(name string, program string) {
	if _, isKnown := recording.Wrote[name]; !isKnown {
		recording.Wrote[name] = program
	}
}
