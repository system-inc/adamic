package main

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/system-inc/steward-go/report"
	"github.com/system-inc/steward-go/steward"

	"github.com/system-inc/adamic/command/steward/plan"
	"github.com/system-inc/adamic/command/steward/records"
	"github.com/system-inc/adamic/command/steward/renames"
	"github.com/system-inc/adamic/compiler/toolchain"
)

// Verify's Preflight steps of Adamic's own, which read the change between STEWARD_BASE and the candidate from git
// alone, before anything builds. Each runs only when the runner hands a base: without one there is no change to read,
// and the step ends Skipped saying so, since it judged nothing, and the command goes on. Each records every finding
// before it returns, so one run lists them all.

// The steps' names, as the report and explain say them.
const (
	planStep    = "Plan"
	renamesStep = "Renames"
	recordsStep = "Records"
)

// checkRenamesDescription says what verify's Renames step checks.
const checkRenamesDescription = "no tracked text, dated records aside, still names a path or package the change " +
	"moved from " + steward.VariableBase + "; runs only when " + steward.VariableBase + " is set"

// checkRecordsDescription says what verify's Records step checks.
const checkRecordsDescription = "no file the change adds or changes is one ahra's push hook would refuse on a push " +
	"to the public repository; runs only when " + steward.VariableBase + " is set"

// judgedChange is the change a Preflight step reads: the base and candidate commits, and the repository that holds
// their history.
type judgedChange struct {
	base      string
	candidate string
	history   string
}

// readJudgedChange reads the change from the runner's inputs: STEWARD_CANDIDATE, or the checkout's `HEAD` when that is
// unset, in STEWARD_HISTORY's repository, or the checkout's when that is unset, as the library's own preflight kit
// reads them. hasBase is false when STEWARD_BASE is unset, and the step then has nothing to read.
func readJudgedChange(stepContext *steward.Context) (change judgedChange, hasBase bool, readError error) {
	if stepContext.Inputs.Base == nil {
		return judgedChange{}, false, nil
	}
	change = judgedChange{base: *stepContext.Inputs.Base, history: stepContext.WorkingDirectory}
	if stepContext.Inputs.History != nil {
		change.history = *stepContext.Inputs.History
		// A relative STEWARD_HISTORY is read from the project's root, as the library reads it.
		if !filepath.IsAbs(change.history) {
			change.history = filepath.Join(stepContext.WorkingDirectory, change.history)
		}
	}
	switch {
	case stepContext.Inputs.Candidate != nil:
		change.candidate = *stepContext.Inputs.Candidate
	case stepContext.Inputs.History == nil:
		change.candidate = "HEAD"
	default:
		// The history is another repository, whose `HEAD` isn't the checkout's, so the checkout's `HEAD` is named by
		// its commit.
		command := toolchain.GitCommandIn(stepContext.WorkingDirectory, "rev-parse", "--verify", "HEAD^{commit}")
		var standardError bytes.Buffer
		command.Stderr = &standardError
		head, headError := command.Output()
		if headError != nil {
			return judgedChange{}, true, steward.Refuse(
				fmt.Sprintf(
					"%s is unset and the checkout's HEAD can't be read, so there is no candidate to judge: %v: %s",
					steward.VariableCandidate,
					headError,
					strings.TrimSpace(standardError.String()),
				),
			)
		}
		change.candidate = strings.TrimSpace(string(head))
	}
	return change, true, nil
}

// skippedWithoutBase ends a step Skipped, for a run handed no base.
func skippedWithoutBase() error {
	return steward.Skip(steward.VariableBase + " is unset, so there is no change to read")
}

// checkPlan is verify's Plan step: every pre-test check over the change between STEWARD_BASE and the candidate, each
// run to its end and every finding listed (command/steward/plan). A history it can't read is a refusal, as it is for
// Renames.
func checkPlan(stepContext *steward.Context) error {
	change, hasBase, changeError := readJudgedChange(stepContext)
	if changeError != nil {
		return changeError
	}
	if !hasBase {
		return skippedWithoutBase()
	}
	return plan.Run(stepContext, plan.Change{
		Base:      change.base,
		Candidate: change.candidate,
		Git:       renames.CommandGit(change.history, toolchain.GitEnvironment()),
	})
}

// checkRenames is verify's Renames step: a Finding for each line of the candidate's text that still names a path or
// Go package the change moved, and one Failure naming them all when there is any. A dated record's line is not a
// finding, since a record keeps naming the paths of its day. A history that can't be read is a refusal: the runner
// handed it, and nothing was judged.
func checkRenames(stepContext *steward.Context) error {
	change, hasBase, changeError := readJudgedChange(stepContext)
	if changeError != nil {
		return changeError
	}
	if !hasBase {
		return skippedWithoutBase()
	}
	listing, listError := renames.List(
		renames.CommandGit(change.history, toolchain.GitEnvironment()),
		change.base,
		change.candidate,
	)
	if listError != nil {
		return steward.Refuse(
			fmt.Sprintf("the moves from %s to %s can't be read: %v", change.base, change.candidate, listError),
		)
	}
	_, writeError := fmt.Fprintf(
		stepContext.StandardOutput,
		"%s: %d moves from %s to %s, %d lines still name one, %d of them in dated records\n",
		renamesStep,
		len(listing.Moves),
		change.base,
		change.candidate,
		len(listing.Hits)+len(listing.RecordHits),
		len(listing.RecordHits),
	)
	if writeError != nil {
		return writeError
	}
	lines := make([]string, 0, len(listing.Hits))
	for _, hit := range listing.Hits {
		lines = append(lines, hit.String())
		if findingError := stepContext.Finding(report.Finding{
			File:    new(hit.File),
			Line:    new(uint64(hit.Line)),
			Rule:    "Renamed" + string(hit.Kind),
			Message: fmt.Sprintf("names %s, which the change moved to %s", hit.Old, hit.New),
		}); findingError != nil {
			return findingError
		}
	}
	if len(listing.Hits) == 0 {
		return nil
	}
	return stepContext.Failure(report.Failure{
		Message: counted(
			len(listing.Hits),
			"line still names",
			"lines still name",
		) + " a path or package the change moved; spell each by its new name",
		Lines: lines,
		Rerun: new(
			fmt.Sprintf("go run ./command/steward renames --base %s --candidate %s", change.base, change.candidate),
		),
	})
}

// checkRecords is verify's Records step: a Finding for each file the change adds or changes that ahra's push hook
// would refuse on a push to the public repository, and one Failure naming them all, each with why, when there is any,
// so a change that would trip the hook goes red here rather than at the push. The listing's counts go on the step's
// output. A history that can't be read is a refusal, as it is for Renames.
func checkRecords(stepContext *steward.Context) error {
	change, hasBase, changeError := readJudgedChange(stepContext)
	if changeError != nil {
		return changeError
	}
	if !hasBase {
		return skippedWithoutBase()
	}
	listing, listError := records.List(change.history, change.base, change.candidate)
	if listError != nil {
		return steward.Refuse(
			fmt.Sprintf("the files %s brings to %s can't be read: %v", change.candidate, change.base, listError),
		)
	}
	// The counts alone: every entry the hook would refuse is a Finding below.
	if writeError := listing.Write(stepContext.StandardOutput, nil); writeError != nil {
		return writeError
	}
	var lines []string
	for _, entry := range listing.Entries {
		if entry.HookRefusal == "" {
			continue
		}
		// Each line as the hook lists a refused file, its path and why.
		lines = append(lines, fmt.Sprintf("%s (%s)", entry.Path, entry.HookRefusal))
		if findingError := stepContext.Finding(report.Finding{
			File: new(entry.Path),
			Rule: "PublicPush" + string(entry.Class),
			Message: fmt.Sprintf(
				"ahra's push hook would refuse it on a push to the public repository: %s; it is %s, %s",
				entry.HookRefusal,
				entry.Class,
				entry.Reason,
			),
		}); findingError != nil {
			return findingError
		}
	}
	if len(lines) == 0 {
		return nil
	}
	return stepContext.Failure(report.Failure{
		Message: counted(
			len(lines),
			"file reads",
			"files read",
		) + " as data to ahra's push hook, which would refuse a push of them to the public repository; " +
			"data, exports, logs and notes go only to a private repository",
		Lines: lines,
		Rerun: new(
			fmt.Sprintf("go run ./command/steward records --base %s --candidate %s", change.base, change.candidate),
		),
	})
}
