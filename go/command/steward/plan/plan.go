// Package plan is verify's Plan step: every check that can judge a change before anything builds, run in one step,
// each to its end whatever the others found, with every finding listed.
//
// Zero (cohere zero, 720 commits) was refused by the gate three rounds running, because each check there stopped at
// its first refusal: the compiler map's census raised before the memory floors ran, and coverage and reads stayed
// unseen until the census passed. The library fails fast between steps, so separate steps would bring the rounds
// back. Here the checks run through steward.RunChecks: each records its findings and one Failure, which carries the
// check's name as its Where, and the step fails once every check has run, so a change learns everything in one round.
// A check that couldn't run judged nothing, so once every check has run the step is refused, never failed: the error
// is the gate's to fix, never the change's, and a runner reads a refusal as no verdict.
//
// The checks:
//
//   - gofmt: each .go file the change adds or changes that gofmt would change (gofmt.go).
//   - The compiler map: the map compiler_census.Map derives at the candidate against the committed one, by
//     compiler_census.Differences (compiler_map.go).
//   - Reads: the reads lines reads_lines writes at the candidate against the committed executors.txt, and each
//     // Reads comment whose glob matches no tracked path and that no allow line of the base's executors.txt
//     exempts (reads.go).
//   - Reads rules: each // Reads comment whose glob Python and Go read apart or that reaches the root's
//     Performance.jsonc, a Performance.jsonc anywhere but the root, and an allow line of the candidate's
//     executors.txt without its why (reads_rules.go).
//   - Coverage: each changed path owned by its directory's package, the package that embeds it, or the nearest above,
//     at the candidate or, for a deleted path, at the base, or covered by a rule of the base's executors.txt; red
//     under `mode enforce` or no mode, a note under `mode report` (coverage.go).
//   - Tools: each name the change's Go code hands os/exec that the base's tools.txt doesn't declare (tools.go).
//   - Floors: each reader of its unit's memory limit without a floor in the base's unit-needs.json, and each
//     reader's floor the change lowers (floors.go).
//   - Launchers: each file of a launcher the candidate declares that launches what it can't vouch for, an import of
//     a launching house package or a name of it with no allow-launch line in the base's executors.txt, and a dead
//     allow-launch line (launchers.go).
//   - Harness: each path of test harness a change with no mutant evidence among its paths touches (harness.go).
//   - Gate logic: each Python test the change touches that a file other than a test reads, unless only moved or
//     excused by the base's gated-tests.json (gate_logic.go).
//   - Size: the change's files and lines past the base's change-size.json, unless a commit of the change says
//     `large: <why>` (size.go).
//
// Harness, gate logic and size are the laws Loom's Queue door held a submitted change to, kept by Adamic Loom's
// ruling for the road where a change lands through a pull request and GitHub's merge queue.
package plan

import (
	"fmt"
	"io"
	"strings"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/renames"
)

// Description says what verify's Plan step checks.
const Description = "every pre-test check, each to its end: gofmt of the change's Go files, the compiler map, the " +
	"reads lines and their globs, the reads rules, coverage of every changed path, each tool the change's Go code " +
	"runs against the base's tools.txt, each reader of the unit's memory limit against the base's unit-needs.json " +
	"floors, each declared launcher against the base's allow-launch lines, mutant evidence for a change to test " +
	"harness, each Python test a file other than a test reads against the base's gated-tests.json, and the " +
	"change's size against the base's change-size.json; runs only when " + steward.VariableBase + " is set"

// check is one of Plan's checks, with the name its output and its Failure's Where say.
type check struct {
	name string
	run  func(judged judged) (outcome, error)
}

// checks are Plan's checks, in the order they run and report.
var checks = []check{
	{name: "gofmt", run: checkGofmt},
	{name: "compiler map", run: func(judged judged) (outcome, error) { return checkCompilerMap(judged.root) }},
	{name: "reads", run: checkReads},
	{name: "reads rules", run: checkReadsRules},
	{name: "coverage", run: checkCoverage},
	{name: "tools", run: checkTools},
	{name: "floors", run: checkFloors},
	{name: "launchers", run: checkLaunchers},
	{name: "harness", run: checkHarness},
	{name: "gate logic", run: checkGateLogic},
	{name: "size", run: checkSize},
}

// judged is what every check reads: the candidate's checkout at root, the change's git, its commits, and the paths
// it changes.
type judged struct {
	root      string
	git       renames.Git
	base      string
	candidate string
	changes   []gate.ChangedPath
}

// Run is the Plan step over change: every check runs through steward.RunChecks, each records its findings, and each
// that found a red records one Failure naming them. A check that couldn't run says why on the step's output, the
// others still run and record what they found, and the step then ends refused naming each check that couldn't run,
// whatever the others found, since Plan judged the change only in part. A change whose paths git can't read is
// refused, since nothing was judged.
func Run(stepContext *steward.Context, change gate.Change) error {
	// Plan reads the tree it judges, gate.JudgedRoot's, while it holds the candidate's commit alone (gate.TreeUnmoved):
	// the checkout on the line's runs, and the candidate's work tree on a run built from the base with a candidate
	// named, which a tool of an earlier step may have written in.
	root, rootError := gate.JudgedRoot(stepContext)
	if rootError != nil {
		return rootError
	}
	if movedError := gate.TreeUnmoved(stepContext); movedError != nil {
		return movedError
	}
	read, readError := readJudged(root, change)
	if readError != nil {
		return steward.Refuse(readError.Error())
	}
	// unrun is why each check that couldn't run didn't. RunChecks runs the checks one after another, so only one
	// writes it at a time.
	var unrun []string
	stepChecks := make([]steward.Check, 0, len(checks))
	for _, each := range checks {
		stepChecks = append(stepChecks, steward.Check{Name: each.name, Run: func(checkContext *steward.Context) error {
			found, checkError := each.run(read)
			if checkError != nil {
				// Ignored: the refusal the step ends with holds the same words, and a log that can't be written loses
				// only what a person reads.
				fmt.Fprintf(checkContext.StandardOutput, "Plan %s: couldn't run: %v\n", each.name, checkError)
				unrun = append(unrun, couldntRun(each.name, checkError))
				return nil
			}
			return recordOutcome(checkContext, each.name, found)
		}})
	}
	checksError := steward.RunChecks(stepContext, stepChecks)
	if len(unrun) > 0 {
		return steward.Refuse(judgedInPart(unrun))
	}
	return checksError
}

// judgedInPart is Plan's refusal when the checks unrun names couldn't run, each why one of them didn't.
func judgedInPart(unrun []string) string {
	return "Plan judged the change only in part: " + strings.Join(unrun, "; ")
}

// readJudged is what every check reads of change, with the candidate's checkout at root. A change whose paths git
// can't read is an error, since no check can judge it.
func readJudged(root string, change gate.Change) (judged, error) {
	git := change.Git()
	changes, changesError := gate.ReadChangedPaths(git, change.Base, change.Candidate)
	if changesError != nil {
		return judged{}, fmt.Errorf("the paths %s changes from %s can't be read: %w", change.Candidate, change.Base,
			changesError)
	}
	return judged{root: root, git: git, base: change.Base, candidate: change.Candidate, changes: changes}, nil
}

// couldntRun is why a check that couldn't run didn't, as Plan's refusal names it.
func couldntRun(name string, checkError error) string {
	return fmt.Sprintf("the %s check couldn't run: %v", name, checkError)
}

// recordOutcome writes one check's findings to the step's output and its report, then fails the check with one
// Failure naming its reds when it found any.
func recordOutcome(stepContext *steward.Context, name string, found outcome) error {
	// Ignored: a log that can't be written loses only what a person reads, since the report holds every finding.
	fmt.Fprintf(stepContext.StandardOutput, "Plan %s: %s, %s\n", name,
		counted(len(found.reds), "finding fails", "findings fail"), counted(len(found.notes), "note", "notes"))
	lines := make([]string, 0, len(found.reds))
	for _, finding := range found.reds {
		lines = append(lines, findingLine(finding))
		writeFindingLine(stepContext.StandardOutput, finding)
		if findingError := stepContext.Finding(finding); findingError != nil {
			return findingError
		}
	}
	for _, finding := range found.notes {
		writeFindingLine(stepContext.StandardOutput, finding)
		if findingError := stepContext.Finding(finding); findingError != nil {
			return findingError
		}
	}
	if len(found.reds) == 0 {
		return nil
	}
	return stepContext.Fail(report.Failure{Message: found.message, Lines: lines})
}

// writeFindingLine writes one finding to a person's log, indented under its check's line.
func writeFindingLine(output io.Writer, finding report.Finding) {
	// Ignored: a log that can't be written loses only what a person reads, since the report holds every finding.
	fmt.Fprintf(output, "  %s\n", findingLine(finding))
}

// findingLine is a finding as one line: its file and its line when it has them, its message and its rule.
func findingLine(finding report.Finding) string {
	place := "."
	if finding.File != nil {
		place = *finding.File
	}
	if finding.Line != nil {
		place = fmt.Sprintf("%s:%d", place, *finding.Line)
	}
	return fmt.Sprintf("%s: %s (%s)", place, finding.Message, finding.Rule)
}

// counted is a count with the words that follow it, singular for one.
func counted(count int, one string, many string) string {
	if count == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", count, many)
}

// lineOf is the number, counting from 1, of the first line of text at or after the line from that holds needle, and
// false when none does.
func lineOf(text string, needle string, from uint64) (uint64, bool) {
	line := uint64(0)
	for each := range strings.Lines(text) {
		line++
		if line >= from && strings.Contains(each, needle) {
			return line, true
		}
	}
	return 0, false
}
