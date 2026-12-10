package main

import (
	"fmt"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/command/steward/gate"
	"github.com/system-inc/adamic/command/steward/plan"
	"github.com/system-inc/adamic/command/steward/records"
	"github.com/system-inc/adamic/command/steward/renames"
)

// Verify's Preflight steps of Adamic's own, which read the change between STEWARD_BASE and the candidate from git
// alone (gate.ReadChange), before anything builds. Each runs only when the runner hands a base: without one there is
// no change to read, and the step ends Skipped saying so, since it judged nothing, and the command goes on. Each
// records every finding before it returns, so one run lists them all.

// The steps' names, as the report and explain say them.
const (
	planStep    = "Plan"
	renamesStep = "Renames"
	recordsStep = "Records"
)

// checkRenamesDescription says what verify's Renames step checks.
const checkRenamesDescription = "no tracked text, dated records and the frozen stage3/adapt names aside, still " +
	"names a path or package the change moved from " + steward.VariableBase + "; runs only when " +
	steward.VariableBase + " is set"

// checkRecordsDescription says what verify's Records step checks.
const checkRecordsDescription = "no file the change adds or changes is one ahra's push hook would refuse on a push " +
	"to the public repository; runs only when " + steward.VariableBase + " is set"

// checkPlan is verify's Plan step: every pre-test check over the change between STEWARD_BASE and the candidate, each
// run to its end and every finding listed (command/steward/plan). A history it can't read is a refusal, as it is for
// Renames.
func checkPlan(stepContext *steward.Context) error {
	change, changeError := gate.ReadChange(stepContext)
	if changeError != nil {
		return changeError
	}
	return plan.Run(stepContext, change)
}

// checkRenames is verify's Renames step: a Finding for each line of the candidate's text that still names a path or
// Go package the change moved, and one Failure naming them all when there is any. A dated record's line is not a
// finding, since a record keeps naming the paths of its day, and neither is a stale name the frozen list holds under
// stage3/adapt, which can't be respelled without rekeying the adapted tree (renames.FrozenFolder); both are counted.
// A history that can't be read, or a frozen list that can't, is a refusal: nothing was judged.
func checkRenames(stepContext *steward.Context) error {
	change, changeError := gate.ReadChange(stepContext)
	if changeError != nil {
		return changeError
	}
	listing, listError := renames.List(change.Git(), change.Base, change.Candidate)
	if listError != nil {
		return steward.Refuse(
			fmt.Sprintf("the moves from %s to %s can't be read: %v", change.Base, change.Candidate, listError),
		)
	}
	_, writeError := fmt.Fprintf(
		stepContext.StandardOutput,
		"%s: %d moves from %s to %s, %d lines still name one, %d of them in dated records and %d frozen\n",
		renamesStep,
		len(listing.Moves),
		change.Base,
		change.Candidate,
		len(listing.Hits)+len(listing.RecordHits)+len(listing.FrozenHits),
		len(listing.RecordHits),
		len(listing.FrozenHits),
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
			fmt.Sprintf("go run ./command/steward renames --base %s --candidate %s", change.Base, change.Candidate),
		),
	})
}

// checkRecords is verify's Records step: a Finding for each file the change adds or changes that ahra's push hook
// would refuse on a push to the public repository, and one Failure naming them all, each with why, when there is any,
// so a change that would trip the hook goes red here rather than at the push. The listing's counts go on the step's
// output. A history that can't be read is a refusal, as it is for Renames.
func checkRecords(stepContext *steward.Context) error {
	change, changeError := gate.ReadChange(stepContext)
	if changeError != nil {
		return changeError
	}
	listing, listError := records.List(change.Repository, change.Base, change.Candidate)
	if listError != nil {
		return steward.Refuse(
			fmt.Sprintf("the files %s brings to %s can't be read: %v", change.Candidate, change.Base, listError),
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
			fmt.Sprintf("go run ./command/steward records --base %s --candidate %s", change.Base, change.Candidate),
		),
	})
}
