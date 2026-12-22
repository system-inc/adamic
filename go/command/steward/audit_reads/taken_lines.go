package audit_reads

import (
	"bufio"
	"errors"
	"io"
	"strings"

	"github.com/system-inc/steward-go/source/gotest"
)

// changedDirectoryLines are the lines testing's Chdir leaves in a test log, in order, each a whole line or, for the
// chdir, how it opens: it opens the directory the test is in, to come back to, moves, which reads `PWD` and logs the
// directory it moved to, and then reads `PWD` again to set it.
var changedDirectoryLines = []string{"open .", "getenv PWD", "chdir ", "getenv PWD"}

// testLogLines are the lines of log that say where it read: its header, each chdir, and each open and stat once for
// the directory it was made in, since a test can read one path hundreds of thousands of times. The open of `.` that
// testing's Chdir makes is left out, only where the log shows that Chdir whole (changedDirectoryLines). whole is
// whether the log opens with its header and ends with its last line: go's testing writes it through a buffer, so a
// process that dies leaves one cut anywhere.
func testLogLines(log io.Reader) (lines []string, whole bool, _ error) {
	taken := takenLines{seen: map[string]bool{}}
	reader := bufio.NewReader(log)
	for first := true; ; first = false {
		line, readError := reader.ReadString('\n')
		if errors.Is(readError, io.EOF) {
			taken.flush()
			return taken.lines, whole && line == "", nil
		}
		if readError != nil {
			return nil, false, readError
		}
		line = strings.TrimSuffix(line, "\n")
		if first {
			whole = line == gotest.LogHeaderLine
		}
		taken.take(line)
	}
}

// takenLines are the lines testLogLines keeps, seen the opens and stats kept since the last chdir, and held the lines
// that may be the start of testing's Chdir, kept back until the log says whether they are.
type takenLines struct {
	lines []string
	seen  map[string]bool
	held  []string
}

// take takes the log's next line.
func (taken *takenLines) take(line string) {
	next := changedDirectoryLines[len(taken.held)]
	if line != next && (next != "chdir " || !strings.HasPrefix(line, next)) {
		taken.flush()
		if line != changedDirectoryLines[0] {
			taken.keep(line)
			return
		}
	}
	taken.held = append(taken.held, line)
	if len(taken.held) == len(changedDirectoryLines) {
		taken.held = taken.held[1:]
		taken.flush()
	}
}

// flush keeps the lines held back, which are no Chdir's, or no more of one.
func (taken *takenLines) flush() {
	for _, line := range taken.held {
		taken.keep(line)
	}
	taken.held = nil
}

// keep keeps line when it says where the log read and hasn't been kept since the last chdir.
func (taken *takenLines) keep(line string) {
	switch {
	case line == gotest.LogHeaderLine || strings.HasPrefix(line, "chdir "):
		clear(taken.seen)
	case taken.seen[line] || !strings.HasPrefix(line, "open ") && !strings.HasPrefix(line, "stat "):
		return
	default:
		taken.seen[line] = true
	}
	taken.lines = append(taken.lines, line)
}
