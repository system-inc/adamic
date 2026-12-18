package a_check

import (
	"fmt"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/gate/executors"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// programSuffix ends the path of every Adamic program.
const programSuffix = ".a"

// selection is what the change asks of the ACheck step, read from its paths, the change's exemptions and each side's
// packages, as run.py's cover sorts the changed .a files for its a-check phase.
type selection struct {
	// programs are the .a files the candidate holds that the change adds or edits outside every package, none exempt,
	// sorted by path, each with its first line's promise.
	programs []program
	// notes are the Findings that judge nothing: a program exempt by the change's exemptions, one the candidate records
	// as no file, and one the change deleted.
	notes []report.Finding
	// candidate is the candidate's tree, read when the change holds a .a, for the imports of a program adamic stops for
	// the darwin platform.
	candidate commitTree
}

// ACheckAsked says the change gives the ACheck step work, read as the step reads it (askedWork): a .a program the
// candidate holds that the change adds or edits outside every package, which the change's exemptions don't name. The
// step ends Skipped when it doesn't, and the units listing leaves the step out. An executors.txt that doesn't
// parse, or a history that can't be read, is the error askedWork answers, as it is for the step.
func ACheckAsked(change gate.Change, changes []gate.ChangedPath) (bool, error) {
	selected, selectError := askedWork(change, changes)
	if selectError != nil {
		return false, selectError
	}
	return selected.asked(), nil
}

// askedWork is what the change asks of the step, read the same way for the step and for ACheckAsked: the change's
// exemptions, none when it holds no executors.txt, and selectPrograms over the change's paths. Its errors are
// gate.ReadPolicy's: an executors.txt that doesn't parse (executors.Parse), the change's red, or a history that can't
// be read, a refusal.
func askedWork(change gate.Change, changes []gate.ChangedPath) (selection, error) {
	policy, found, policyError := gate.ReadPolicy(change, reads_lines.ExecutorsPath, executors.Parse)
	if policyError != nil {
		return selection{}, policyError
	}
	if !found {
		if deletedError := gate.RefuseDeletedPolicy(change, reads_lines.ExecutorsPath); deletedError != nil {
			return selection{}, deletedError
		}
	}
	selected, selectError := selectPrograms(change, policy, changes)
	if selectError != nil {
		return selection{}, steward.Refuse(
			fmt.Sprintf("the change's .a programs can't be read from its history: %v", selectError),
		)
	}
	return selected, nil
}

// asked says the selection holds a program for adamic c to check: its notes alone judge nothing.
func (selected selection) asked() bool {
	return len(selected.programs) > 0
}

// selectPrograms reads what the change asks of the step: each .a path the candidate holds, owned or not by its package
// at the candidate, and each .a path the change deleted, a rename's old path among them, owned or not by its package at
// the base, the tree that held it. Neither tree is read when the change touches no .a.
func selectPrograms(change gate.Change, policy executors.Policy, changes []gate.ChangedPath) (selection, error) {
	var selected selection
	var held []gate.ChangedPath
	var deleted []string
	for _, changed := range changes {
		if strings.HasSuffix(changed.CandidatePath, programSuffix) {
			held = append(held, changed)
		}
		if changed.Deleted() && strings.HasSuffix(changed.BasePath, programSuffix) {
			deleted = append(deleted, changed.BasePath)
		}
	}
	if len(held) > 0 {
		candidate, treeError := readCommitTree(change.Git(), change.Candidate)
		if treeError != nil {
			return selected, treeError
		}
		selected.candidate = candidate
		var blobs []string
		for _, changed := range held {
			isOwned, ownerError := candidate.owned(changed.CandidatePath)
			if ownerError != nil {
				return selected, ownerError
			}
			if isOwned {
				continue
			}
			if glob := policy.ExemptedBy(changed.CandidatePath); glob != "" {
				selected.notes = append(selected.notes, report.Finding{
					File: new(changed.CandidatePath),
					Rule: "ExemptProgram",
					Message: fmt.Sprintf("not checked: the change's %s exempts it as a .a that isn't an Adamic "+
						"program (`%s %s`)", reads_lines.ExecutorsPath, executors.ExemptionWord, glob),
				})
				continue
			}
			if !isFileMode(changed.CandidateMode) {
				selected.notes = append(selected.notes, report.Finding{
					File: new(changed.CandidatePath),
					Rule: "NotAProgram",
					Message: fmt.Sprintf("not checked: the candidate records it with mode %s, not as a file, so it "+
						"holds no program of its own", changed.CandidateMode),
				})
				continue
			}
			selected.programs = append(selected.programs, program{path: changed.CandidatePath})
			blobs = append(blobs, changed.CandidateBlob)
		}
		contents, readError := gate.ReadBlobs(change.Git(), blobs)
		if readError != nil {
			return selected, readError
		}
		for index := range selected.programs {
			content, read := contents[blobs[index]]
			if !read {
				return selected, fmt.Errorf("git cat-file gave no contents for %s", selected.programs[index].path)
			}
			selected.programs[index].promise = promiseOf(content)
		}
	}
	if len(deleted) > 0 {
		base, treeError := readCommitTree(change.Git(), change.Base)
		if treeError != nil {
			return selected, treeError
		}
		for _, deletedPath := range deleted {
			isOwned, ownerError := base.owned(deletedPath)
			if ownerError != nil {
				return selected, ownerError
			}
			if isOwned {
				continue
			}
			selected.notes = append(selected.notes, report.Finding{
				File: new(deletedPath),
				Rule: "DeletedProgram",
				Message: "not checked: the change deletes it or moves it away, so nothing is left at this path for " +
					"adamic c to check",
			})
		}
	}
	slices.SortFunc(selected.programs, func(first program, second program) int {
		return strings.Compare(first.path, second.path)
	})
	return selected, nil
}
