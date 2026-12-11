package main

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/steward"
)

// testEventLineBound is the longest line testEvents reads: go test -json writes one event to a line, and a test's
// output can make one long. A longer line is let go, and the events then can't say whether the test ran.
const testEventLineBound = 16 << 20

// testEvents reads what one `go test -json` writes on standard output, a line at a time: how each test ended, by its
// whole name, and what was said, as go test prints it without -json. RunTool answers only once the go test's output
// has ended, so the events are read only after every write to them is done, and hold no lock.
type testEvents struct {
	// pending is the start of a line not yet ended. unread is set once a line passed testEventLineBound and was let go.
	pending []byte
	unread  bool
	// ended is each test's last pass, fail or skip, by its whole name.
	ended map[string]string
	// said are the last lines said, at most steward.ToolOutputKept bytes of them.
	said      []string
	saidBytes int
}

func (events *testEvents) Write(text []byte) (int, error) {
	events.pending = append(events.pending, text...)
	for {
		end := bytes.IndexByte(events.pending, '\n')
		if end < 0 {
			break
		}
		events.readLine(events.pending[:end])
		events.pending = events.pending[end+1:]
	}
	if len(events.pending) > testEventLineBound {
		events.unread = true
		events.pending = nil
	}
	// A copy, so the bytes already read are let go.
	events.pending = slices.Clone(events.pending)
	return len(text), nil
}

// flush reads a last line the go test left unended.
func (events *testEvents) flush() {
	if len(events.pending) > 0 {
		events.readLine(events.pending)
		events.pending = nil
	}
}

// readLine reads one line the go test wrote, its newline taken off.
func (events *testEvents) readLine(line []byte) {
	var event struct{ Action, Test, Output string }
	// go test -json writes only events on standard output, and anything else there is said as it stands.
	if json.Unmarshal(line, &event) != nil {
		events.say(strings.TrimSuffix(string(line), "\r"))
		return
	}
	switch event.Action {
	case "output", "build-output":
		// A `=== RUN` frame only announces a test.
		if text := strings.TrimRight(event.Output, "\n"); !strings.HasPrefix(text, "=== ") {
			events.say(text)
		}
	case "pass", "fail", "skip":
		if event.Test != "" {
			events.ended[event.Test] = event.Action
		}
	}
}

// say keeps one line said, letting go of the first ones once more than steward.ToolOutputKept bytes are held.
func (events *testEvents) say(line string) {
	events.said = append(events.said, line)
	events.saidBytes += len(line) + 1
	for events.saidBytes > steward.ToolOutputKept && len(events.said) > 1 {
		events.saidBytes -= len(events.said[0]) + 1
		events.said = events.said[1:]
	}
}
