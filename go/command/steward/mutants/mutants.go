// Package mutants is verify's Mutants step: each mutant a `*.mutants.md` the change adds or edits declares, its patch
// applied to a scratch checkout of the candidate and its test run there, must turn that test red. A mutant is the
// evidence that a check can fail, so a change that offers one is held to it, and a row that can't be run is no
// evidence at all.
package mutants

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/adaptation"
	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/renames"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// MutantsName is the Mutants step's name, as the report, explain and --step say it.
const MutantsName = "Mutants"

// MutantsDescription says what verify's Mutants step checks.
const MutantsDescription = "each mutant a *.mutants.md the change adds or edits declares is in machine form " +
	"(its Patch, Red and Run cells) and, its patch applied to a scratch checkout of the candidate, turns its Red " +
	"test red when its Run command runs; runs only when " + steward.VariableBase + " is set and the change adds or " +
	"edits a *.mutants.md"

// MutantsInputs are what Mutants reads, for a listing to key it on: the whole tree, since a mutant's run reads
// whatever its test reads, in a checkout of the candidate with the mutant's patch applied.
var MutantsInputs = gate.Inputs{
	Packages: []string{},
	Paths:    []string{"."},
	Note:     "a mutant's run reads whatever its test reads, in a checkout of the candidate with its patch applied",
}

// treeName is the name of the one directory the step's scratch holds at a time: a mutant's checkout.
const treeName = "tree"

// inTree is the script bash runs a mutant's Run command with: in the mutant's checkout, its first argument, in a
// bash of its own, as a person runs the command from the root.
const inTree = `cd -- "$1" && exec bash -c "$2"`

// lastLinesKept is how many of a run's last lines a red says.
const lastLinesKept = 8

// Mutants is verify's Mutants step. Each path the change adds, edits or moves to whose name ends .mutants.md is a
// declaration, and so is each such file in the directory of a stage 3 adapter the change adds or edits, since an
// adapter's mutants are its plants and must stay red whenever it changes (declarationsFor). Each is read at the
// candidate: every row of its tables headed `| Mutant |` is a mutant, named
// `<file>:<row>`, its rows counted from 1 across the file. A row is in machine form when its Patch cell is an exact
// .patch path in the tree, its Red cell the one test the patch turns red, and its Run cell the command that runs it;
// any other row is a red at its line, and so is a declaration with no such table, since a mutant nothing can run
// proves nothing.
//
// Each row in machine form gets a checkout of its own, a worktree of the candidate in a scratch directory, with each
// submodule at the pin the candidate names: linked to the checkout's own, its repository or the files laid with none,
// when that is at the pin, and otherwise checked out from the history's modules (gate.Worktree.LaySubmodules). There
// the row's patch is applied with git apply, and its Run command runs in bash, with the gate's variables. The mutant
// holds when the run exits other than 0 and says its test's own failure: Go's `--- FAIL: <test> (` or unittest's
// `FAIL: <test> (`. A patch that doesn't apply, a run that passes, and a run that fails some other way are each a red
// at the row's line. The checkout is removed before the next row, so no row sees another's patch.
//
// A change that adds or edits no declaration ends Skipped. A submodule pin no place this box holds, a bash this box
// can't run, and a run a signal stopped are NotNow, since a box that has them can judge it. A change that can't be
// read, or a scratch that can't be made, is a refusal.
func Mutants(stepContext *steward.Context) error {
	change, changeError := gate.ReadChange(stepContext)
	if changeError != nil {
		return changeError
	}
	git := change.Git()
	changes, changesError := gate.ReadChangedPaths(git, change.Base, change.Candidate)
	if changesError != nil {
		return steward.Refuse(
			fmt.Sprintf("the paths %s changes from %s can't be read: %v", change.Candidate, change.Base, changesError),
		)
	}
	declarations, declarationsError := declarationsFor(change, changes)
	if declarationsError != nil {
		return steward.Refuse(fmt.Sprintf("the adapters' mutants at %s can't be read: %v", change.Candidate,
			declarationsError))
	}
	if len(declarations) == 0 {
		return steward.Skip("no *" + declarationSuffix + " added or edited in this change, nor beside an adapter it " +
			"changes")
	}
	var blobs []string
	for _, declared := range declarations {
		blobs = append(blobs, declared.CandidateBlob)
	}
	contents, readError := gate.ReadBlobs(git, blobs)
	if readError != nil {
		return steward.Refuse(fmt.Sprintf("the change's *%s can't be read at %s: %v", declarationSuffix,
			change.Candidate, readError))
	}
	rerun := fmt.Sprintf("%s=%s go run ./go/command/steward verify --step %s", steward.VariableBase, change.Base,
		MutantsName)
	var reds []report.Finding
	var runnable []row
	for _, declared := range declarations {
		rows := readRows(declared.CandidatePath, contents[declared.CandidateBlob])
		if len(rows) == 0 {
			reds = append(reds, report.Finding{
				File: new(declared.CandidatePath),
				Rule: "MutantsWithoutTable",
				Message: "declares no mutant row: write each mutant as a row of a table headed `| Mutant |`, in " +
					"machine form: " + machineForm,
			})
			continue
		}
		for _, each := range rows {
			if len(each.unread) > 0 {
				reds = append(reds, report.Finding{
					File: new(each.file),
					Line: new(each.line),
					Rule: "MutantNotInMachineForm",
					Message: fmt.Sprintf("%s: its %s %s; write the row in machine form: %s", each.name(),
						strings.Join(each.unread, " and "), unreadWords(len(each.unread)), machineForm),
				})
				continue
			}
			runnable = append(runnable, each)
		}
	}
	for _, finding := range reds {
		if findingError := stepContext.Finding(finding); findingError != nil {
			return findingError
		}
	}
	// A row's red stays in the report even when a later row can't be judged here.
	runReds, runError := runRows(stepContext, change, runnable)
	for _, finding := range runReds {
		if findingError := stepContext.Finding(finding); findingError != nil {
			return findingError
		}
	}
	if runError != nil {
		return runError
	}
	reds = append(reds, runReds...)
	// Ignored: a log that can't be written loses only what a person reads, since the report holds every finding.
	fmt.Fprintf(stepContext.StandardOutput, "%s: %d declarations, %d mutants in machine form run, %d reds\n",
		MutantsName, len(declarations), len(runnable), len(reds))
	if len(reds) == 0 {
		return nil
	}
	lines := make([]string, 0, len(reds))
	for _, finding := range reds {
		place := *finding.File
		if finding.Line != nil {
			place = fmt.Sprintf("%s:%d", place, *finding.Line)
		}
		lines = append(lines, place+": "+finding.Message)
	}
	return stepContext.Fail(report.Failure{
		Message: counted(len(reds), "red", "reds") + " in the mutants this change declares: a mutant is evidence " +
			"that its test can fail only in machine form and red on that test, so fix each at its row",
		Lines: lines,
		Rerun: new(rerun),
	})
}

// MutantsAsked says the change gives the Mutants step work: it adds, edits or moves to a path whose name ends
// .mutants.md, or changes an adapter whose directory holds one (declarationsFor). The step ends Skipped when it
// doesn't, and the units listing leaves the step out.
func MutantsAsked(change gate.Change, changes []gate.ChangedPath) (bool, error) {
	declarations, declarationsError := declarationsFor(change, changes)
	return len(declarations) > 0, declarationsError
}

// declarationsFor are the declarations the change asks the step to run, in path order, each once: the ones it adds,
// edits or moves to (declarationsOf), and each the candidate holds directly in the directory of a stage 3 adapter
// the change adds or edits, read from git (adaptation.AdapterDeclarations).
func declarationsFor(change gate.Change, changes []gate.ChangedPath) ([]gate.ChangedPath, error) {
	declarations := declarationsOf(changes)
	adapters, _ := adaptation.ChangedAdapters(changes)
	if len(adapters) == 0 {
		return declarations, nil
	}
	beside, besideError := adaptation.AdapterDeclarations(change.Git(), change.Candidate, adapters)
	if besideError != nil {
		return nil, besideError
	}
	for _, declared := range beside {
		if !slices.ContainsFunc(declarations, func(listed gate.ChangedPath) bool {
			return listed.CandidatePath == declared.CandidatePath
		}) {
			declarations = append(declarations, declared)
		}
	}
	slices.SortFunc(declarations, func(first gate.ChangedPath, second gate.ChangedPath) int {
		return strings.Compare(first.CandidatePath, second.CandidatePath)
	})
	return declarations, nil
}

// declarationsOf are the change's paths that declare mutants at the candidate, in path order: each it adds, edits or
// moves to whose name ends .mutants.md and that is a file there, its link or submodule left out.
func declarationsOf(changes []gate.ChangedPath) []gate.ChangedPath {
	var declarations []gate.ChangedPath
	for _, changed := range changes {
		if changed.CandidatePath == "" || !strings.HasSuffix(changed.CandidatePath, declarationSuffix) {
			continue
		}
		if changed.CandidateMode != "100644" && changed.CandidateMode != "100755" {
			continue
		}
		declarations = append(declarations, changed)
	}
	slices.SortFunc(declarations, func(first gate.ChangedPath, second gate.ChangedPath) int {
		return strings.Compare(first.CandidatePath, second.CandidatePath)
	})
	return declarations
}

// runRows runs each row in its own checkout, in order, and answers a red for each that doesn't hold. A checkout
// whose submodules the box can't give, or a row the box can't run, ends the step there.
func runRows(stepContext *steward.Context, change gate.Change, rows []row) ([]report.Finding, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	// Each row's checkout is made from git at the candidate, and lays its submodules from the tree the step judges
	// (gate.JudgedRoot) or the history's modules (Worktree.LaySubmodules): the checkout's tree on the line's runs, and
	// the candidate's work tree on a run built from the base with a candidate named, read while it holds the
	// candidate's commit alone (gate.TreeUnmoved).
	root, rootError := gate.JudgedRoot(stepContext)
	if rootError != nil {
		return nil, rootError
	}
	if movedError := gate.TreeUnmoved(stepContext); movedError != nil {
		return nil, movedError
	}
	scratch, scratchError := os.MkdirTemp("", "steward-mutants-")
	if scratchError != nil {
		return nil, steward.Refuse(fmt.Sprintf("no scratch directory for the mutants' checkouts: %v", scratchError))
	}
	defer removeScratch(stepContext, scratch)
	var reds []report.Finding
	for _, each := range rows {
		red, rowError := runRow(stepContext, change, root, filepath.Join(scratch, treeName), each)
		if rowError != nil {
			return reds, rowError
		}
		if red != nil {
			reds = append(reds, *red)
		}
	}
	return reds, nil
}

// runRow runs one row in a checkout of its own at directory, its submodules laid from the tree at root or the
// history's modules (gate.Worktree.LaySubmodules), removed again before it answers, and answers its red, nil when the
// mutant holds. A submodule pin no place holds ends the step NotNow before the row runs. A row whose run left the tree
// at root moved, through the links into its submodules, fails the step (gate.TreeUnmoved).
func runRow(
	stepContext *steward.Context,
	change gate.Change,
	root string,
	directory string,
	each row,
) (*report.Finding, error) {
	tree, addError := gate.AddWorktree(change, change.Candidate, directory, nil)
	// A closure, so the removal reads the links LaySubmodules adds after this line.
	defer func() { removeTree(stepContext, tree) }()
	if addError != nil {
		return nil, steward.Refuse(fmt.Sprintf("no checkout of %s for %s: %v", change.Candidate, each.name(),
			addError))
	}
	if layError := tree.LaySubmodules(change, root); layError != nil {
		return nil, layError
	}
	red := report.Finding{File: new(each.file), Line: new(each.line)}
	_, applyError := renames.CommandGit(tree.Directory, toolchain.GitEnvironment())(nil, "apply", each.patch)
	if applyError != nil {
		var gitError *renames.GitError
		if !errors.As(applyError, &gitError) || gitError.ExitCode <= 0 {
			return nil, steward.Refuse(fmt.Sprintf("git apply couldn't run for %s: %v", each.name(), applyError))
		}
		said(stepContext, each, "its patch doesn't apply")
		red.Rule = "MutantPatchDoesntApply"
		red.Message = fmt.Sprintf("%s: %s doesn't apply to the candidate (git apply: %s); refresh the patch so it "+
			"plants the mutant in this tree", each.name(), each.patch, oneLine(gitError.StandardError))
		return &red, nil
	}
	ran, runError := stepContext.RunTool(steward.Tool{
		Name:      "bash",
		Arguments: []string{"-c", inTree, MutantsName, tree.Directory, each.run},
		Variables: gate.Variables(""),
	})
	if runError != nil {
		if stepContext.Err() != nil {
			return nil, runError
		}
		return nil, steward.NotNow(fmt.Sprintf("bash couldn't run %s on this box, so nothing was judged: %v; a box "+
			"with bash can judge it", each.name(), runError))
	}
	if ran.ExitCode == -1 {
		return nil, steward.NotNow(fmt.Sprintf("a signal stopped %s's run before it judged, as a box out of memory "+
			"does: %s; a box with more room can judge it", each.name(), lastLines(ran.Lines())))
	}
	if movedError := gate.TreeUnmoved(stepContext); movedError != nil {
		return nil, movedError
	}
	switch {
	case ran.ExitCode == 0:
		said(stepContext, each, "its run passed")
		red.Rule = "MutantNotCaught"
		red.Message = fmt.Sprintf("%s: with %s applied, `%s` exited 0, so %s doesn't catch the mutant; make the "+
			"test fail on it, or fix the row", each.name(), each.patch, each.run, each.test)
	case redOn(ran.Lines(), each.test):
		said(stepContext, each, fmt.Sprintf("red on %s", each.test))
		return nil, nil
	default:
		said(stepContext, each, fmt.Sprintf("its run exited %d without %s's own failure", ran.ExitCode, each.test))
		red.Rule = "MutantRedOnAnotherTest"
		red.Message = fmt.Sprintf("%s: with %s applied, `%s` exited %d without a failure line of %s's own, so "+
			"something else failed (another test, a build, a test name the row misspells): %s", each.name(),
			each.patch, each.run, ran.ExitCode, each.test, lastLines(ran.Lines()))
	}
	return &red, nil
}

// redOn says a run's lines hold the named test's own failure: Go's `--- FAIL: <test> (`, at any indent, or
// unittest's `FAIL: <test> (` at the start of a line.
func redOn(lines []string, test string) bool {
	for _, line := range lines {
		if strings.HasPrefix(strings.TrimLeft(line, " \t"), "--- FAIL: "+test+" (") ||
			strings.HasPrefix(line, "FAIL: "+test+" (") {
			return true
		}
	}
	return false
}

// said writes a line on the step's output saying how a mutant's run went, for a person reading the log.
func said(stepContext *steward.Context, each row, what string) {
	// Ignored: a log that can't be written loses only what a person reads, since the report holds every finding.
	fmt.Fprintf(stepContext.StandardOutput, "%s: %s (%s): %s\n", MutantsName, each.name(), each.patch, what)
}

// removeTree removes a mutant's checkout. One it can't remove is said on the step's output, since a checkout left in
// the temporary directory changes no verdict, and the next row's checkout is then refused.
func removeTree(stepContext *steward.Context, tree gate.Worktree) {
	if removeError := tree.Remove(); removeError != nil {
		// Ignored: a log that can't be written loses only what a person reads.
		fmt.Fprintf(stepContext.StandardOutput, "%s: the checkout %s stays: %v\n", MutantsName, tree.Directory,
			removeError)
	}
}

// removeScratch removes the step's scratch directory, empty once each checkout in it is removed. One it can't remove
// is said on the step's output, since a directory left in the temporary directory changes no verdict.
func removeScratch(stepContext *steward.Context, scratch string) {
	if removeError := os.Remove(scratch); removeError != nil {
		// Ignored: a log that can't be written loses only what a person reads.
		fmt.Fprintf(stepContext.StandardOutput, "%s: the scratch directory %s stays: %v\n", MutantsName, scratch,
			removeError)
	}
}

// lastLines is the last of a run's lines in one line, "nothing said" when there are none.
func lastLines(lines []string) string {
	if len(lines) == 0 {
		return "nothing said"
	}
	return strings.Join(lines[max(0, len(lines)-lastLinesKept):], "; ")
}

// oneLine is what git said, its lines joined, "nothing said" when it said nothing.
func oneLine(text string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return "nothing said"
	}
	return strings.ReplaceAll(trimmed, "\n", "; ")
}

// unreadWords is what a red says of the cells that don't read, agreeing with how many there are.
func unreadWords(count int) string {
	if count == 1 {
		return "cell doesn't read"
	}
	return "cells don't read"
}

// counted is a count with the word that follows it, singular for one.
func counted(count int, one string, many string) string {
	if count == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", count, many)
}
