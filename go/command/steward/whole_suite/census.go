package whole_suite

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/internal/skip_census"
)

// SkipCensusPath is the skip census's rows, each a skip of Adamic's tests the census classes.
const SkipCensusPath = gate.PolicyFolder + "skip-census.json"

// The rules of a skip's Finding the census fails: one no row classes, one whose row says the run lacked an input it
// needs, and a pending one whose branch is on main, or can't be asked about, while the test still skips.
const (
	SkipUnclassedRule     = "SkipUnclassed"
	SkipRequiredInputRule = "SkipRequiredInput"
	SkipPendingRule       = "SkipPendingOverdue"
)

// censusSkips holds each test the suite skipped to the skip census, so a skipped test never reads green: a Finding
// for each skip the census fails, then a Failure naming them all, and its summary said on the step's output. The rows
// are read as commit, the commit the suite ran, records them in the history the runner laid, since the change's own
// steward judges it; a change that classes its own skip is held by the review of the census, a guarded path on Loom's
// integrate road. A commit that holds no rows classes nothing. A run that skipped nothing reads no rows. A run that
// names no base is refused, as is a census whose rows the history can't give, and rows that don't read are the
// change's red. Each package with
// a skip the census fails is marked in events (failCensus), so a fill writes it no pass (writePasses). A package a
// Integrate or a Preview reused never ran, so it said no event and no skip of its own is held here: its skips were held
// to the census on the fill whose pass it reused.
func censusSkips(stepContext *steward.Context, commit string, history string, events *suiteEvents) error {
	if events.census.Skips() == 0 {
		return nil
	}
	if stepContext.BaseCommit() == nil {
		return steward.Refuse(fmt.Sprintf("the suite skipped %d tests and %s is unset, so there is no change "+
			"to read the skip census's %s of", events.census.Skips(), steward.VariableBaseCommit, SkipCensusPath))
	}
	change := gate.Change{Base: *stepContext.BaseCommit(), Candidate: commit, Repository: history}
	rows, held, rowsError := gate.ReadPolicy(change, SkipCensusPath, skip_census.Load)
	if rowsError != nil {
		return rowsError
	}
	verdicts := events.census.Verdicts(rows, nil, runtime.GOOS)
	rowsSaid := "the change's " + SkipCensusPath
	if !held {
		rowsSaid = "no rows, since the change holds no " + SkipCensusPath
	}
	// Ignored: a log that can't be written loses only what a person reads.
	fmt.Fprintf(stepContext.StandardOutput, "%s: the skip census, by %s: %s\n", TestsName, rowsSaid,
		skip_census.Summary(verdicts))
	var listed []string
	for _, verdict := range verdicts {
		if !verdict.Fails {
			continue
		}
		events.failCensus(verdict.Package)
		if findingError := stepContext.Finding(skipFinding(verdict)); findingError != nil {
			return findingError
		}
		listed = append(listed, verdict.Package+" "+verdict.Test)
	}
	if len(listed) == 0 {
		return nil
	}
	return stepContext.Failure(report.Failure{
		Message: fmt.Sprintf("%d of the tests Adamic's suite skipped at %s fail the skip census, by %s: a skipped "+
			"test passes nothing, so each needs a row classing it there, landed first", len(listed), commit,
			rowsSaid),
		Lines: listed,
	})
}

// skipFinding is a skip the census failed as its Finding: about no file, since go names a package by its import path,
// its message saying the test, its package and why the census fails it, its lines what the test said before it
// skipped.
func skipFinding(verdict skip_census.Verdict) report.Finding {
	rule := SkipUnclassedRule
	switch verdict.Class {
	case skip_census.ClassRequiredInput:
		rule = SkipRequiredInputRule
	case skip_census.VerdictPendingLanded, skip_census.VerdictPendingUnknown:
		rule = SkipPendingRule
	}
	var lines []string
	for line := range strings.Lines(verdict.Output) {
		lines = keptLines(lines, strings.TrimRight(line, "\n"))
	}
	return report.Finding{
		Rule:    rule,
		Message: fmt.Sprintf("%s skipped in %s, %s: %s", verdict.Test, verdict.Package, verdict.Class, verdict.Says),
		Lines:   lines,
	}
}
