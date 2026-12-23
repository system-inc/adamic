package whole_suite

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/system-inc/adamic/go/internal/skip_census"
)

// eventLineBound is the longest line suiteEvents reads: go test -json writes one event to a line, and a test's output
// can make one long. A longer line is let go whole.
const eventLineBound = 16 << 20

// outputLinesKept is how many of a test's last lines a failure keeps, as many as a report keeps of a Finding's.
const outputLinesKept = 30

// suiteEvents reads what one `go test -json` writes on standard output, a line at a time: how many tests passed,
// failed and skipped, a subtest and the test holding it each one, each failure with the last lines it said, in the
// order go ended them, and every event for the skip census (census.go). A test that failed because a subtest did is no
// failure of its own, since the subtest names it, and a package that failed with no test failing failed outside them,
// with the last lines it said under any of its tests. Only a running test's and a running package's lines are held,
// so the whole suite's output never is. RunTool answers only once the go test's output has ended, so the events are
// read only after every write to them is done, and hold no lock.
type suiteEvents struct {
	// pending is the start of a line not yet ended.
	pending []byte
	passed  uint64
	failed  uint64
	skipped uint64
	// packagesPassed and packagesFailed count each package's own end, go test's `ok` and `FAIL` lines.
	packagesPassed uint64
	packagesFailed uint64
	// passedPackages are the packages that ended with their own pass, each with go test's `ok` line for it, the line
	// a fill's pass carries (verdict_plan.go), and censusFailing the packages one of whose skips the census failed.
	passedPackages map[string]string
	censusFailing  map[string]bool
	// failedPackages are the packages that ended with their own fail, each with how long go said it took.
	failedPackages map[string]time.Duration
	// tookPackages are how long go said each package that ended took, whether it passed or failed.
	tookPackages map[string]time.Duration
	// packageEnded is told each package that ended with its own pass or fail, as its line is read; nil tells no one.
	packageEnded func(importPath string)
	// running are the last lines each test still running said, by package and test, a package's own under no test.
	running map[testKey][]string
	// packageLines are the last lines each package still running said, its build's, its own and every one of its
	// tests', in the order go wrote them: what a package that fails outside any test said last. A test binary's
	// crash, a panic outside a test's goroutine, an exit, a signal, is said under the test go last named, which then
	// never ends, so the package's own lines hold only go test's `FAIL` line.
	packageLines map[string][]string
	// failedBelow are the tests one of whose subtests failed, and failingPackages the packages one of whose tests did.
	failedBelow     map[testKey]bool
	failingPackages map[string]bool
	failures        []testFailure
	// said are the last lines that weren't events, for a failure no event names.
	said []string
	// census reads every event, for the skip census to class each skip once the suite has ended.
	census skip_census.Census
}

func (events *suiteEvents) Write(text []byte) (int, error) {
	events.pending = append(events.pending, text...)
	for {
		end := bytes.IndexByte(events.pending, '\n')
		if end < 0 {
			break
		}
		events.readLine(events.pending[:end])
		events.pending = events.pending[end+1:]
	}
	if len(events.pending) > eventLineBound {
		events.pending = nil
	}
	// A copy, so the bytes already read are let go.
	events.pending = slices.Clone(events.pending)
	return len(text), nil
}

// flush reads a last line the go test left unended.
func (events *suiteEvents) flush() {
	if len(events.pending) > 0 {
		events.readLine(events.pending)
		events.pending = nil
	}
}

// readLine reads one line the go test wrote, its newline taken off.
func (events *suiteEvents) readLine(line []byte) {
	var event struct {
		Action, Package, ImportPath, Test, Output string
		Elapsed                                   float64
	}
	if json.Unmarshal(line, &event) != nil {
		events.said = keptLines(events.said, strings.TrimSuffix(string(line), "\r"))
		return
	}
	if events.running == nil {
		events.running = map[testKey][]string{}
		events.failedBelow = map[testKey]bool{}
		events.failingPackages = map[string]bool{}
		events.failedPackages = map[string]time.Duration{}
		events.tookPackages = map[string]time.Duration{}
		events.passedPackages = map[string]string{}
		events.packageLines = map[string][]string{}
	}
	events.census.Read(skip_census.Event{
		Action:  event.Action,
		Package: event.Package,
		Test:    event.Test,
		Output:  event.Output,
	})
	key := testKey{packagePath: event.Package, test: event.Test}
	if event.Test == "" && (event.Action == "pass" || event.Action == "fail") {
		events.tookPackages[event.Package] = time.Duration(event.Elapsed * float64(time.Second))
	}
	switch event.Action {
	case "output":
		output := strings.TrimRight(event.Output, "\n")
		events.running[key] = keptLines(events.running[key], output)
		events.packageLines[event.Package] = keptLines(events.packageLines[event.Package], output)
	case "build-output":
		// A build's output names the package it builds as `<import path> [<import path>.test]`, and go's fail for
		// that package follows it.
		built, _, _ := strings.Cut(event.ImportPath, " ")
		output := strings.TrimRight(event.Output, "\n")
		events.running[testKey{packagePath: built}] = keptLines(events.running[testKey{packagePath: built}], output)
		events.packageLines[built] = keptLines(events.packageLines[built], output)
	case "pass", "skip":
		events.count(event.Action, key)
		if event.Action == "pass" && event.Test == "" {
			events.passedPackages[event.Package] = passLineOf(events.running[key])
			events.sayEnded(event.Package)
		}
		delete(events.running, key)
		if event.Test == "" {
			delete(events.packageLines, event.Package)
		}
	case "fail":
		events.count(event.Action, key)
		if event.Test == "" {
			events.failedPackages[event.Package] = time.Duration(event.Elapsed * float64(time.Second))
			events.sayEnded(event.Package)
		}
		events.fail(key)
	}
}

// count counts one test's end, or a package's own pass or fail, a package with no test files skipping uncounted.
func (events *suiteEvents) count(action string, key testKey) {
	if key.test == "" {
		switch action {
		case "pass":
			events.packagesPassed++
		case "fail":
			events.packagesFailed++
		}
		return
	}
	switch action {
	case "pass":
		events.passed++
	case "skip":
		events.skipped++
	case "fail":
		events.failed++
	}
}

// fail records a test's or a package's fail: a failure of its own when nothing below it failed, and its parent, or
// its package, marked as holding one that did. A package's failure holds the last lines it said under any test
// (packageLines), since what it failed of may be said under a test that never ended.
func (events *suiteEvents) fail(key testKey) {
	lines := events.running[key]
	delete(events.running, key)
	if key.test == "" {
		packageLines := events.packageLines[key.packagePath]
		delete(events.packageLines, key.packagePath)
		if !events.failingPackages[key.packagePath] {
			events.failures = append(events.failures, testFailure{testKey: key, lines: packageLines})
		}
		return
	}
	events.failingPackages[key.packagePath] = true
	if last := strings.LastIndex(key.test, "/"); last >= 0 {
		events.failedBelow[testKey{packagePath: key.packagePath, test: key.test[:last]}] = true
	}
	if events.failedBelow[key] {
		delete(events.failedBelow, key)
		return
	}
	events.failures = append(events.failures, testFailure{testKey: key, lines: lines})
}

// sayEnded tells packageEnded that the package at importPath ended.
func (events *suiteEvents) sayEnded(importPath string) {
	if events.packageEnded != nil {
		events.packageEnded(importPath)
	}
}

// endedPackages are the packages whose own end the go test said, each by whether it passed.
func (events *suiteEvents) endedPackages() map[string]bool {
	ended := map[string]bool{}
	for importPath := range events.passedPackages {
		ended[importPath] = true
	}
	for importPath := range events.failedPackages {
		ended[importPath] = false
	}
	return ended
}

// failCensus marks a package one of whose skips the skip census failed, so a fill writes it no pass.
func (events *suiteEvents) failCensus(packagePath string) {
	if events.censusFailing == nil {
		events.censusFailing = map[string]bool{}
	}
	events.censusFailing[packagePath] = true
}

// passLineOf is go test's `ok` line for a package, the last of the package's own lines that opens with it, "" when
// none does.
func passLineOf(lines []string) string {
	for index := len(lines) - 1; index >= 0; index-- {
		if strings.HasPrefix(lines[index], "ok ") {
			return lines[index]
		}
	}
	return ""
}

// keptLines is lines with line added in a list of its own, its first let go once there are more than
// outputLinesKept, and lines itself as it was. A `=== ` frame only announces a test, and is never kept.
func keptLines(lines []string, line string) []string {
	if strings.HasPrefix(line, "=== ") {
		return lines
	}
	kept := append(slices.Clip(lines), line)
	return kept[max(0, len(kept)-outputLinesKept):]
}
