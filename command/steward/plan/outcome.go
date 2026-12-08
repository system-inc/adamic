package plan

import (
	"slices"

	"github.com/system-inc/steward-go/source/report"
)

// outcome is what one check found. reds are findings that fail the step, each named again in the check's one
// Failure; notes are findings that fail nothing. message says what the reds are, and is read only when there are any.
type outcome struct {
	reds    []report.Finding
	notes   []report.Finding
	message string
}

// withLaunchFinding is found with finding among its reds when the change's, and among its notes otherwise, the
// base's.
func (found outcome) withLaunchFinding(finding report.Finding, isChanges bool) outcome {
	if isChanges {
		found.reds = append(slices.Clip(found.reds), finding)
		return found
	}
	finding.Message += "; the base holds it, so it fails no change that leaves it alone"
	found.notes = append(slices.Clip(found.notes), finding)
	return found
}
