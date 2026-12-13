package skip_census

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// modulePrefix opens the import path of each of Adamic's packages, before the package's directory.
const modulePrefix = "github.com/system-inc/adamic/"

// The verdicts a skip no row classes as itself takes.
const (
	// VerdictCovered is a skip a later pass of the same test in the same run covers.
	VerdictCovered = "covered"
	// VerdictUnknown is a skip no row classes, or one whose row doesn't hold.
	VerdictUnknown = "unknown"
	// VerdictPendingTask is the review lane's skip that awaits a task by its own words.
	VerdictPendingTask = "pending-task"
	// VerdictPendingLanded is a pending skip whose branch is on main while the test still skips.
	VerdictPendingLanded = "pending-landed"
	// VerdictPendingUnknown is a pending skip whose branch can't be asked about.
	VerdictPendingUnknown = "pending-unknown"
)

// awaitsInOutput is a skip with no row whose message says what it awaits, pending by its own words: 'awaits
// <branch>: <reason>' is checked against main like a pending row, and 'awaits #<task>: <reason>', which no box can
// check, is taken only from the review lane's own tests.
var awaitsInOutput = regexp.MustCompile(`awaits (#[0-9a-z]{6,9}|[A-Za-z0-9][A-Za-z0-9._/-]*): \S`)

// Landed says whether a branch is on main. An error means it can't be told, which fails the skip closed.
type Landed func(branch string) (bool, error)

// Event is one event go test -json writes, as the census reads it: its action, its package's import path, its test,
// "" for the package's own, and what an output event says.
type Event struct {
	Action  string
	Package string
	Test    string
	Output  string
}

// Verdict is what the census says of one skip: the skip's package and test, what it said before it skipped, its
// class (a row's, or one of the Verdict words), the Id of the row that classes it, what that row provides or why the
// skip reads as it does, and whether it fails the run.
type Verdict struct {
	Package string
	Test    string
	Output  string
	Class   string
	Id      string
	Says    string
	Fails   bool
}

// Census reads a run's go test events in the order the run wrote them (Read), and then classes each skip it read
// (Verdicts). It holds what a test said only while the test runs, so the whole suite's output never is held.
type Census struct {
	position int
	// running is what each running test has said, by package and test.
	running map[string]string
	// passed are the tests that passed anywhere in the run, and lastPass where each last passed.
	passed   map[string]bool
	lastPass map[string]int
	skips    []skipped
}

// skipped is one skip the census read: its event, what its test said before it, and where in the run it ended.
type skipped struct {
	event    Event
	output   string
	position int
}

// Read reads the run's next event. A package's own skip, its [no test files], is no test's.
func (census *Census) Read(event Event) {
	if census.running == nil {
		census.running = map[string]string{}
		census.passed = map[string]bool{}
		census.lastPass = map[string]int{}
	}
	census.position++
	if event.Test == "" {
		return
	}
	key := event.Package + "/" + event.Test
	switch event.Action {
	case "output":
		census.running[key] += event.Output
	case "skip":
		census.skips = append(census.skips,
			skipped{event: event, output: census.running[key], position: census.position})
		delete(census.running, key)
	case "pass":
		census.passed[key] = true
		census.lastPass[key] = census.position
		delete(census.running, key)
	case "fail":
		delete(census.running, key)
	}
}

// Skips is how many skips of tests the census read.
func (census *Census) Skips() int {
	return len(census.skips)
}

// Verdicts classes every skip the census read by rows, on a run on platform, a `GOOS` value, asking landed whether
// a pending skip's branch is on main; with landed nil a pending skip can't be checked and reads unknown. A skip a later
// pass of its test covers needs no row. Otherwise its rows are those whose file is in the skip's package and whose
// callers name its top-level test, and each rule row that covers it; of several, those whose message the skip said;
// and a lone row whose reason the census can read is held to it, so a row naming a test can't take a different skip
// of it. Exactly one row classes a skip, or it is unknown, unless its message says what it awaits.
func (census *Census) Verdicts(rows []Row, landed Landed, platform string) []Verdict {
	verdicts := make([]Verdict, 0, len(census.skips))
	for _, each := range census.skips {
		verdicts = append(verdicts, census.verdictOf(each, rows, landed, platform))
	}
	return verdicts
}

// verdictOf is the census's verdict on one skip (Verdicts).
func (census *Census) verdictOf(each skipped, rows []Row, landed Landed, platform string) Verdict {
	event := each.event
	verdict := Verdict{Package: event.Package, Test: event.Test, Output: each.output}
	key := event.Package + "/" + event.Test
	if last, passedLater := census.lastPass[key]; passedLater && last > each.position {
		verdict.Class = VerdictCovered
		verdict.Says = "passed later in the same run"
		return verdict
	}
	directory := strings.TrimPrefix(event.Package, modulePrefix)
	test, _, _ := strings.Cut(event.Test, "/")
	var candidates []Row
	for _, row := range rows {
		if strings.TrimSuffix(row.File, "/"+lastSegment(row.File)) == directory && slices.Contains(row.Callers, test) {
			candidates = append(candidates, row)
		}
	}
	for _, row := range rows {
		if ruleCovers(row, directory, event.Test, each.output) && !slices.ContainsFunc(candidates,
			func(other Row) bool { return other.File == row.File && other.Id == row.Id }) {
			candidates = append(candidates, row)
		}
	}
	if len(candidates) > 1 {
		var matched []Row
		for _, row := range candidates {
			literal, unquoteError := strconv.Unquote(row.Message)
			if unquoteError == nil && skipReasonMatches(literal, each.output) {
				matched = append(matched, row)
			}
		}
		candidates = matched
	}
	// A lone candidate is held to its reason too; a pending row is held to its reason by checkPending and by main.
	if len(candidates) == 1 && candidates[0].Class != ClassPending {
		if literal, declared := declaredReason(candidates[0]); declared && !skipReasonMatches(literal, each.output) {
			candidates = nil
		}
	}
	if found := awaitsInOutput.FindStringSubmatch(each.output); len(candidates) == 0 && found != nil {
		if strings.HasPrefix(found[1], "#") {
			if reviewLane(event.Package, test) {
				verdict.Class = VerdictPendingTask
				verdict.Says = "awaits " + found[1]
				return verdict
			}
		} else if landed != nil {
			return pendingVerdict(verdict, found[1], "skip message", landed)
		}
	}
	if len(candidates) != 1 {
		verdict.Class = VerdictUnknown
		verdict.Fails = true
		if len(candidates) == 0 {
			verdict.Says = "no row classes it"
		} else {
			verdict.Says = fmt.Sprintf("%d rows class it, and its message tells none of them apart", len(candidates))
		}
		return verdict
	}
	row := candidates[0]
	verdict.Id = row.Id
	if why := unmet(row, event.Package, platform, census.passed); why != "" {
		verdict.Class = VerdictUnknown
		verdict.Says = why
		verdict.Fails = true
		return verdict
	}
	switch row.Class {
	case ClassPending:
		if landed == nil || checkPending(row) != nil {
			verdict.Class = VerdictUnknown
			verdict.Says = "its row is pending, and whether " + row.Awaits + " is on main can't be asked here"
			verdict.Fails = true
			return verdict
		}
		return pendingVerdict(verdict, row.Awaits, row.Id, landed)
	case ClassRequiredInput:
		verdict.Fails = true
	case ClassMeasurement, ClassNotApplicable, ClassOptInLane:
	default:
		verdict.Class = VerdictUnknown
		verdict.Says = "its row's class " + strconv.Quote(row.Class) + " isn't one the census knows"
		verdict.Fails = true
		return verdict
	}
	verdict.Class = row.Class
	verdict.Says = row.Provides
	return verdict
}

// pendingVerdict is verdict for a skip that awaits branch, as source (a row's Id or its own message) says: pending
// while the branch is off main, and failing once it is on main with the test still skipping, or when landed can't
// tell.
func pendingVerdict(verdict Verdict, branch string, source string, landed Landed) Verdict {
	if verdict.Id == "" {
		verdict.Id = source
	}
	on, landedError := landed(branch)
	switch {
	case landedError != nil:
		verdict.Class = VerdictPendingUnknown
		verdict.Says = fmt.Sprintf("awaits %s: %v", branch, landedError)
		verdict.Fails = true
	case on:
		verdict.Class = VerdictPendingLanded
		verdict.Says = "awaits " + branch + ", which is on main, and the test still skips"
		verdict.Fails = true
	default:
		verdict.Class = ClassPending
		verdict.Says = "awaits " + branch
	}
	return verdict
}

// Summary counts verdicts as the census's last line says them: every skip, the required inputs missing, the skips
// it couldn't class, the pending ones and the covered ones.
func Summary(verdicts []Verdict) string {
	counts := map[string]int{}
	for _, verdict := range verdicts {
		switch verdict.Class {
		case VerdictPendingTask:
			counts[ClassPending]++
		default:
			counts[verdict.Class]++
		}
	}
	return fmt.Sprintf("skips=%d required-input=%d unknown=%d pending=%d covered=%d", len(verdicts),
		counts[ClassRequiredInput], counts[VerdictUnknown], counts[ClassPending], counts[VerdictCovered])
}

// lastSegment is a slash-separated path's last segment.
func lastSegment(path string) string {
	return path[strings.LastIndex(path, "/")+1:]
}
