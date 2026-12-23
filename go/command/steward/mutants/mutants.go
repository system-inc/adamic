// Package mutants is verify's Mutants step: each mutant a `*.mutants.md` the change adds or edits declares, its patch
// applied to a scratch checkout of the candidate and its test run there, must turn that test red. A mutant is the
// evidence that a check can fail, so a change that offers one is held to it, and a row that can't be run is no
// evidence at all.
package mutants

import (
	"errors"
	"fmt"
	"io/fs"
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
	"test red when its Run command runs; runs only when " + steward.VariableBaseCommit + " is set and the change " +
	"adds or edits a *.mutants.md"

// MutantsInputs are what Mutants reads, for a listing to key it on: the whole tree, since a mutant's run reads
// whatever its test reads, in a checkout of the candidate with the mutant's patch applied.
var MutantsInputs = gate.Inputs{
	Packages: []string{},
	Paths:    []string{"."},
	Note:     "a mutant's run reads whatever its test reads, in a checkout of the candidate with its patch applied",
}

// treeName is the name of a mutant's checkout in the step's scratch, before the place of its row among those run.
const treeName = "tree"

// temporaryName is the name of a row's temporary directory beside its checkout, before the same place.
const temporaryName = "tmp"

// jobTemporaryVariable names the temporary directory to go/setup/sandboxed-job.sh, which otherwise gives every command
// of a job the scratch's one.
const jobTemporaryVariable = "SANDBOXED_JOB_TMPDIR"

// redOnAnotherTest is the rule of a run that failed without its test's own failure.
const redOnAnotherTest = "MutantRedOnAnotherTest"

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
// proves nothing. A row whose Run command settles products is red too, before it runs, unless its declaration says why
// (settlesUnsaid).
//
// Each row in machine form gets a checkout of its own, a worktree of the candidate in a scratch directory, with each
// submodule at the pin the candidate names: linked to the checkout's own, its repository or the files laid with none,
// when that is at the pin, and otherwise checked out from the history's modules (gate.Worktree.LaySubmodules). There
// the row's patch is applied with git apply, and its Run command runs in bash, with the gate's variables. The mutant
// holds when the run exits other than 0 and says its test's own failure: Go's `--- FAIL: <test> (` or unittest's
// `FAIL: <test> (`. A patch that doesn't apply, a run that passes, and a run that fails some other way are each a red
// at the row's line. Each checkout is removed as its row ends, and no two rows share one, so no row sees another's
// patch.
//
// Rows run side by side, as many as the machine has room for (rowsAtOnce), but for those that settle products, and a
// row that doesn't hold there runs again alone before it counts (endRows). The report names the reds in the
// declarations' order.
//
// A change that adds or edits no declaration ends Skipped. A submodule pin no place this box holds, a bash this box
// can't run, and a run a signal stopped are NotNow, since a box that has them can judge it. A change that can't be
// read, or a scratch that can't be made, is a refusal.
func Mutants(stepContext *steward.Context) error {
	return judge(stepContext, rowsAtOnce)
}

// judge is the Mutants step with room saying how many rows run side by side.
func judge(stepContext *steward.Context, room func() (int, error)) error {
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
	rerun := fmt.Sprintf("%s=%s go tool steward verify --step %s", steward.VariableBaseCommit, change.Base,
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
			if settlesUnsaid(each, contents[declared.CandidateBlob]) {
				reds = append(reds, report.Finding{
					File: new(each.file),
					Line: new(each.line),
					Rule: "MutantSettlesWithoutWhy",
					Message: fmt.Sprintf("%s: its run builds products first (%s), which takes a merge minutes with "+
						"nothing beside it, and nearly no test needs one. Take the call out and run the row. If its "+
						"test then says a product isn't built ahead, put it back, with a line above the table that "+
						"opens `%s` and says which", each.name(), settlingCall, settlesBecause),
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
	runReds, runError := runRows(stepContext, change, runnable, room)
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

// runRows runs each row in its own checkout, side by side where it can (endRows), and answers a red for each that
// doesn't hold, in the rows' order. A checkout whose submodules the box can't give, or a row the box can't run, ends
// the step with the reds of the rows before it.
func runRows(
	stepContext *steward.Context,
	change gate.Change,
	rows []row,
	room func() (int, error),
) ([]report.Finding, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	// Each row's checkout is made from git at the candidate, and lays its submodules from the tree the step judges, the
	// change's read-only copy (gate.JudgedRoot), or the history's modules (Worktree.LaySubmodules).
	root, rootError := gate.JudgedRoot(stepContext)
	if rootError != nil {
		return nil, rootError
	}
	scratch, scratchError := os.MkdirTemp("", "steward-mutants-")
	if scratchError != nil {
		return nil, steward.Refuse(fmt.Sprintf("no scratch directory for the mutants' checkouts: %v", scratchError))
	}
	defer removeScratch(stepContext, scratch)
	atOnce, atOnceError := room()
	if atOnceError != nil {
		return nil, atOnceError
	}
	outcomes := endRows(stepContext, rows, atOnce, func(index int) outcome {
		// What the row leaves in its temporary directory goes when it ends: an adapted TypeScript tree is 84,000 files,
		// and a job's scratch may hold a million.
		temporary := filepath.Join(scratch, fmt.Sprintf("%s-%d", temporaryName, index+1))
		if makeError := os.Mkdir(temporary, 0o700); makeError != nil {
			return outcome{failure: steward.Refuse(fmt.Sprintf("no temporary directory for %s: %v", rows[index].name(),
				makeError))}
		}
		defer removeTemporary(stepContext, temporary)
		red, rowError := runRow(stepContext, change, root, filepath.Join(scratch, fmt.Sprintf("%s-%d", treeName,
			index+1)), temporary, rows[index])
		return outcome{red: red, failure: rowError}
	})
	var reds []report.Finding
	for _, ended := range outcomes {
		if ended.failure != nil {
			return reds, ended.failure
		}
		if ended.red != nil {
			reds = append(reds, *ended.red)
		}
	}
	// A step ended before a row was run has nothing to say of it.
	return reds, stepContext.Err()
}

// runRow runs one row in a checkout of its own at directory, its submodules laid from the tree at root or the
// history's modules (gate.Worktree.LaySubmodules), removed again before it answers, with temporary as its temporary
// directory, and answers its red, nil when the mutant holds. A submodule pin no place holds ends the step NotNow before
// the row runs. A row reads the tree at root only through the links into its submodules, which the copy holds
// read-only.
func runRow(
	stepContext *steward.Context,
	change gate.Change,
	root string,
	directory string,
	temporary string,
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
	variables := gate.Variables("")
	variables["TMPDIR"], variables[jobTemporaryVariable] = temporary, temporary
	ran, runError := stepContext.RunTool(steward.Tool{
		Name:      "bash",
		Arguments: []string{"-c", inTree, MutantsName, tree.Directory, each.run},
		Variables: variables,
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
	switch {
	case ran.ExitCode == 0:
		said(stepContext, each, "its run passed")
		red.Rule = "MutantNotCaught"
		red.Message = fmt.Sprintf("%s: with %s applied, `%s` exited 0, so %s doesn't catch the mutant; make the "+
			"test fail on it, or fix the row", each.name(), each.patch, each.run, each.test)
	case redOn(ran, each.test):
		said(stepContext, each, fmt.Sprintf("red on %s, in %.0f s", each.test, ran.Seconds))
		return nil, nil
	default:
		said(stepContext, each, fmt.Sprintf("its run exited %d without %s's own failure", ran.ExitCode, each.test))
		red.Rule = redOnAnotherTest
		red.Message = fmt.Sprintf("%s: with %s applied, `%s` exited %d without a failure line of %s's own, so "+
			"something else failed (another test, a build, a test name the row misspells): %s", each.name(),
			each.patch, each.run, ran.ExitCode, each.test, lastLines(ran.Lines()))
	}
	return &red, nil
}

// redOn says what a run said holds the named test's own failure: Go's `--- FAIL: <test> (`, at any indent, or
// unittest's `FAIL: <test> (` at the start of a line. It reads all of the output that was kept, not Lines' last few,
// since a test says it failed before all that it logged, which may run to more. A first line whose start was let go is
// left out.
func redOn(ran steward.ToolResult, test string) bool {
	lines := strings.Split(string(ran.Output), "\n")
	if ran.OutputCut > 0 {
		lines = lines[1:]
	}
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
// the temporary directory changes no verdict; a row run again at its place is then refused.
func removeTree(stepContext *steward.Context, tree gate.Worktree) {
	if removeError := tree.Remove(); removeError != nil {
		// Ignored: a log that can't be written loses only what a person reads.
		fmt.Fprintf(stepContext.StandardOutput, "%s: the checkout %s stays: %v\n", MutantsName, tree.Directory,
			removeError)
	}
}

// removeTemporary removes a row's temporary directory with what the row left in it, a copy of the read-only TypeScript
// source among it, whose folders are made its owner's to write first. One it can't remove is said on the step's output,
// since a directory left in the temporary directory changes no verdict.
func removeTemporary(stepContext *steward.Context, temporary string) {
	writableError := filepath.WalkDir(temporary, func(path string, entry fs.DirEntry, pathError error) error {
		if pathError != nil || !entry.IsDir() {
			return pathError
		}
		return os.Chmod(path, 0o700)
	})
	// A folder that couldn't be made writable matters only when the removal then fails, which says so.
	if removeError := os.RemoveAll(temporary); removeError != nil {
		// Ignored: a log that can't be written loses only what a person reads.
		fmt.Fprintf(stepContext.StandardOutput, "%s: the temporary directory %s stays: %v\n", MutantsName, temporary,
			errors.Join(writableError, removeError))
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
