// Package cohere_check is verify's CohereCheck step, run.py's cohere-check (#yzcmrwg): cohere's lint over the whole
// tree, read for the files the change touches. It builds the cohere the tree pins from the tree's own checkout, runs
// it read-only as Codebase's census runs it, and fails the change for each finding in a file it touched, so main stays
// at cohere zero.
package cohere_check

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate"
)

// CohereCheckName is the CohereCheck step's name, as the report, explain and --step say it.
const CohereCheckName = "CohereCheck"

// CohereCheckDescription says what verify's CohereCheck step checks.
const CohereCheckDescription = "cohere, built from the cohere the tree pins, finds nothing in a file the change " +
	"touches; runs only when " + steward.VariableBase + " is set and the change touches a Go or TypeScript file " +
	"cohere judges"

// CohereCheckInputs are what CohereCheck reads, for a listing to key it on: every tracked Go and TypeScript file,
// cohere's settings files beside them, and the cohere checkout the tree pins, so it is keyed on the whole tree, as
// run.py's cohere-check was.
var CohereCheckInputs = gate.Inputs{
	Packages: []string{},
	Paths:    []string{"."},
	Note: "cohere judges every tracked Go and TypeScript file by the settings in the tree, with the cohere the " +
		"tree pins",
}

// judgedSuffixes are the files whose change asks for the check: Go and TypeScript, the languages cohere lints over
// the tree.
var judgedSuffixes = []string{".go", ".ts", ".tsx", ".mts", ".cts"}

// unjudgedPrefixes are the places the check never judges for the change: the submodules and the vendored upstream
// the gofmt rule already leaves alone, which cohere's own settings ignore the same way.
var unjudgedPrefixes = []string{"cohere/", "libraries/", "adamic/language/upstream/", "go/performance/game/"}

// SourceDirectories are where a tree keeps the cohere it pins, in the order they are tried.
var SourceDirectories = []string{"libraries/cohere", "cohere"}

// CommandPackage is the package of cohere's command, built in its source directory.
const CommandPackage = "./command/cohere"

// gitlinkMode is the mode git records a submodule's pin with.
const gitlinkMode = "160000"

// goFlagsVariable is the variable the go command reads its default flags from.
const goFlagsVariable = "GOFLAGS"

// UnsetVariables are what cohere is built and run without: a box's `GOFLAGS` (the image's `-mod=vendor`) and a
// workspace break cohere's own Go loading, as Codebase's census found.
var UnsetVariables = []string{goFlagsVariable, "GOWORK"}

// scratchBinary, scratchOutput and scratchCache are what the step's scratch directory holds: the cohere it builds, what
// that cohere printed, and the folder cohere keeps its caches in (CacheDirectoryFlag).
const (
	scratchBinary = "cohere"
	scratchOutput = "cohere.jsonl"
	scratchCache  = "cache"
)

// CacheDirectoryFlag names the absolute folder cohere keeps every cache of its run in, in place of
// `<root>/.cache/cohere` in the tree it judges, so the step writes nothing but its own scratch and runs beside the
// steps that read the same tree.
const CacheDirectoryFlag = "--cache-directory"

// CohereCheck is verify's CohereCheck step, run.py's cohere-check: it builds cohere from the tree's own checkout of
// its pin (`go build ./command/cohere`, cgo off, `GOFLAGS` and `GOWORK` unset), runs it over the whole tree as
// Codebase's census does (`cohere --no-fix --json`, no path arguments) with its caches kept in the step's scratch
// (CacheDirectoryFlag), and fails the change with a finding at each file and line cohere names in a file the change
// touches. A change that touches no Go or TypeScript file cohere judges ends Skipped, since it gave the step no work.
//
// A summary's gaps are read for the roots the change touches: a root holding a changed file whose types or lint phase
// never ran (phasesNotRun naming either, or a phase not reached, as when types bailed) judged none of its files, so it
// is red too, a finding naming the root and cohere's own reason (unjudgedRoots), since one type error blinds a
// project's lint. The gaps every clean tree shows are not (knownGap): a Swift engine a Linux box lacks
// (engineUnavailable), a root with nothing to check, the records input-fixture roots whose main.ts is missing on
// purpose, and the Go files built only off Linux and Darwin (unchecked). Cohere's exit code says nothing here, since
// it exits 1 on a clean tree for that Swift gap.
//
// A run that judged nothing is never a pass: a cohere that won't build, or one that writes no summary record, ends
// the step Refused, and a pin this checkout hasn't laid ends it NotNow, since a box that lays the tree's submodules
// can judge it.
func CohereCheck(stepContext *steward.Context) error {
	change, changeError := gate.ReadChange(stepContext)
	if changeError != nil {
		return changeError
	}
	changes, changesError := gate.ReadChangedPaths(change.Git(), change.Base, change.Candidate)
	if changesError != nil {
		return steward.Refuse(
			fmt.Sprintf("the paths %s changes from %s can't be read: %v", change.Candidate, change.Base, changesError),
		)
	}
	touched := map[string]bool{}
	judged := []string{}
	for _, changed := range changes {
		if changed.CandidatePath == "" {
			continue
		}
		touched[changed.CandidatePath] = true
		if judgedChange(changed) {
			judged = append(judged, changed.CandidatePath)
		}
	}
	if len(judged) == 0 {
		return steward.Skip("no Go or TypeScript file cohere judges in this change")
	}
	// cohere is built from the judged tree's pin and run over that tree (gate.JudgedRoot), the checkout on the line's
	// runs and the candidate's work tree on a run built from the base with a candidate named, each read while the tree
	// holds the candidate's commit alone (gate.TreeUnmoved).
	root, rootError := gate.JudgedRoot(stepContext)
	if rootError != nil {
		return rootError
	}
	if movedError := gate.TreeUnmoved(stepContext); movedError != nil {
		return movedError
	}
	source, sourceError := cohereSource(root, change)
	if sourceError != nil {
		return sourceError
	}
	made, scratchError := os.MkdirTemp("", "steward-cohere-check-")
	if scratchError != nil {
		return steward.Refuse(fmt.Sprintf("no scratch directory for the cohere it builds: %v", scratchError))
	}
	defer removeScratch(stepContext, made)
	// cohere refuses a relative cache folder, and a temporary directory named by a relative `TMPDIR` is one.
	scratch, absoluteError := filepath.Abs(made)
	if absoluteError != nil {
		return steward.Refuse(fmt.Sprintf("the scratch directory %s can't be named from the root: %v", made,
			absoluteError))
	}
	binary := filepath.Join(scratch, scratchBinary)
	built, buildError := stepContext.RunTool(steward.Tool{
		Name:      "go",
		Arguments: []string{"build", "-trimpath", "-buildvcs=false", "-o", binary, CommandPackage},
		Directory: source,
		Variables: toolVariables(map[string]string{"CGO_ENABLED": "0"}),
		Unset:     UnsetVariables,
		UnderTest: true,
	})
	if buildError != nil {
		return refusedUnlessCutOff(stepContext, "go build of cohere in "+source, buildError)
	}
	if built.Failed() {
		return steward.Refuse(fmt.Sprintf(
			"cohere at the tree's pin in %s didn't build on this box (go build exited %d), so there is no cohere to "+
				"judge by: %s",
			source,
			built.ExitCode,
			lastLines(built.Lines(), 8),
		))
	}
	outputPath := filepath.Join(scratch, scratchOutput)
	output, createError := os.Create(outputPath)
	if createError != nil {
		return steward.Refuse(fmt.Sprintf("no file to keep cohere's records in: %v", createError))
	}
	ran, runError := stepContext.RunTool(steward.Tool{
		Name:           binary,
		Arguments:      []string{"--no-fix", "--json", CacheDirectoryFlag, filepath.Join(scratch, scratchCache)},
		StandardOutput: output,
		Variables:      toolVariables(nil),
		Unset:          UnsetVariables,
		UnderTest:      true,
	})
	closeError := output.Close()
	if runError != nil {
		return refusedUnlessCutOff(stepContext, "cohere --no-fix --json", runError)
	}
	if closeError != nil {
		return steward.Refuse(fmt.Sprintf("cohere's records couldn't be kept: %v", closeError))
	}
	// cohere's records name the tree's files by their place on the disk, so they are read only of a tree it left as
	// the candidate's commit.
	if movedError := gate.TreeUnmoved(stepContext); movedError != nil {
		return movedError
	}
	counted, readError := readRecords(outputPath, rootsOf(root), touched)
	if readError != nil {
		return steward.Refuse(fmt.Sprintf("cohere's records couldn't be read back: %v", readError))
	}
	unjudged := unjudgedRoots(counted.summaryRecords, judged)
	// Ignored: a log that can't be written loses only what a person reads, since the report holds every finding.
	fmt.Fprintf(stepContext.StandardOutput, "%s: %d changed files cohere judges; cohere wrote %d records (%d "+
		"summaries, %d unreadable lines) and %d findings over the tree, %d in files this change touches; %d roots "+
		"holding them left unjudged; it kept its caches in %s\n", CohereCheckName, len(judged), counted.records,
		counted.summaries, counted.unreadable, counted.findingsInTree, len(counted.findings), len(unjudged),
		filepath.Join(scratch, scratchCache))
	if counted.summaries == 0 {
		reason := fmt.Sprintf(
			"cohere wrote no summary record (%d records, %d unreadable lines, exit %d), so it judged nothing, and "+
				"its silence is no pass: %s",
			counted.records,
			counted.unreadable,
			ran.ExitCode,
			lastLines(ran.Lines(), 8),
		)
		if ran.ExitCode == -1 {
			return steward.NotNow(reason + "; a signal stopped it, as a box out of memory does, and a box with " +
				"more room can judge it")
		}
		return steward.Refuse(reason)
	}
	if len(counted.findings) == 0 && len(unjudged) == 0 {
		return nil
	}
	reds := append(slices.Clone(counted.findings), unjudged...)
	lines := make([]string, 0, len(reds))
	for _, red := range reds {
		lines = append(lines, red.place+": "+red.said)
		if findingError := stepContext.Finding(red.finding); findingError != nil {
			return findingError
		}
	}
	said := []string{}
	if len(counted.findings) > 0 {
		said = append(said, "cohere found "+counted.countOfFindings()+" in the files this change touches")
	}
	if len(unjudged) > 0 {
		said = append(said, fmt.Sprintf("cohere judged none of the files this change touches in %d %s, since "+
			"its types or lint phase never ran there", len(unjudged), countedNoun(len(unjudged), "root", "roots")))
	}
	return stepContext.Fail(report.Failure{
		Message: strings.Join(said, ", and ") + "; fix each in this landing, since main holds at cohere zero",
		Lines:   lines,
		Rerun: new(fmt.Sprintf("%s=%s go run ./go/command/steward verify --step %s", steward.VariableBase, change.Base,
			CohereCheckName)),
	})
}

// CohereCheckAsked says the change gives the CohereCheck step work: it leaves a Go or TypeScript file cohere judges at
// the candidate (judgedChange). The step ends Skipped when it doesn't, and the units listing leaves the step out.
func CohereCheckAsked(changes []gate.ChangedPath) bool {
	return slices.ContainsFunc(changes, judgedChange)
}

// judgedChange is whether one entry of the change asks for the check: a file the candidate holds, not a submodule's
// pin, that judgedFile takes.
func judgedChange(changed gate.ChangedPath) bool {
	return changed.CandidatePath != "" && changed.CandidateMode != gitlinkMode && judgedFile(changed.CandidatePath)
}

// judgedFile is whether a changed path asks for the check: a Go or TypeScript file in a place cohere judges for the
// change.
func judgedFile(path string) bool {
	for _, suffix := range judgedSuffixes {
		if strings.HasSuffix(path, suffix) {
			return judgedPath(path)
		}
	}
	return false
}

// judgedPath is whether cohere's findings on a path count against a change that touches it.
func judgedPath(path string) bool {
	for _, prefix := range unjudgedPrefixes {
		if strings.HasPrefix(path, prefix) {
			return false
		}
	}
	return true
}

// cohereSource is the directory, relative to root, the tree the step judges, of the cohere checkout the tree pins:
// the first of SourceDirectories that holds a go.mod. With none laid, a pin the candidate records is a checkout this
// box didn't lay, NotNow, and a candidate that pins no cohere is a refusal, since there is no cohere to judge by.
func cohereSource(root string, change gate.Change) (string, error) {
	for _, directory := range SourceDirectories {
		module := filepath.Join(root, filepath.FromSlash(directory), "go.mod")
		if information, statError := os.Stat(module); statError == nil && information.Mode().IsRegular() {
			return directory, nil
		}
	}
	listed, listError := change.Git()(
		nil,
		append([]string{"ls-tree", "-z", "--full-tree", change.Candidate, "--"}, SourceDirectories...)...,
	)
	if listError != nil {
		return "", steward.Refuse(fmt.Sprintf("the candidate %s's tree can't be read for its cohere pin: %v",
			change.Candidate, listError))
	}
	for entry := range strings.SplitSeq(string(listed), "\x00") {
		// `<mode> <type> <object>\t<path>`
		description, entryPath, found := strings.Cut(entry, "\t")
		words := strings.Fields(description)
		if found && len(words) == 3 && words[0] == gitlinkMode {
			return "", steward.NotNow(fmt.Sprintf(
				"the candidate pins cohere at %s in %s, and this checkout hasn't laid it, so the cohere to judge by "+
					"can't be built here; a box that lays the tree's submodules can judge it",
				words[2],
				entryPath,
			))
		}
	}
	return "", steward.Refuse(fmt.Sprintf(
		"the checkout holds no cohere with a go.mod in %s, and the candidate pins none there, so there is no cohere "+
			"to judge by",
		strings.Join(SourceDirectories, " or "),
	))
}

// toolVariables are the variables go and cohere run with: the gate's lane variables, as run.py's spawn sets them for
// every command, without `GOFLAGS`, which UnsetVariables takes out, and own laid over them.
func toolVariables(own map[string]string) map[string]string {
	variables := gate.Variables("")
	delete(variables, goFlagsVariable)
	maps.Copy(variables, own)
	return variables
}

// refusedUnlessCutOff is what a tool that couldn't be run ends the step with: the deadline's own error when the
// step's Context has ended, so the run reads a timeout, and otherwise a refusal naming what couldn't run, since a
// tool that never ran judged nothing and fails no change.
func refusedUnlessCutOff(stepContext *steward.Context, what string, runError error) error {
	if stepContext.Err() != nil {
		return runError
	}
	return steward.Refuse(fmt.Sprintf("%s couldn't be run: %v", what, runError))
}

// lastLines is the last few of a tool's lines in one line, "nothing said" when there are none.
func lastLines(lines []string, most int) string {
	if len(lines) == 0 {
		return "nothing said"
	}
	return strings.Join(lines[max(0, len(lines)-most):], "; ")
}

// rootsOf is the root as the step names it and as its symbolic links resolve, each ending in a slash: cohere names a
// file by the absolute path it reads it at, and its working directory may be either spelling.
func rootsOf(workingDirectory string) []string {
	roots := []string{filepath.ToSlash(workingDirectory) + "/"}
	if resolved, resolveError := filepath.EvalSymlinks(workingDirectory); resolveError == nil &&
		resolved != workingDirectory {
		roots = append(roots, filepath.ToSlash(resolved)+"/")
	}
	return roots
}

// removeScratch removes the step's scratch directory: the files it holds, each by its name, and cohere's cache folder
// whole, since cohere names the files it keeps there. One it can't remove is said on the step's output, since a file
// left behind in the temporary directory changes no verdict.
func removeScratch(stepContext *steward.Context, scratch string) {
	cache := filepath.Join(scratch, scratchCache)
	if removeError := os.RemoveAll(cache); removeError != nil {
		// Ignored: a log that can't be written loses only what a person reads.
		fmt.Fprintf(stepContext.StandardOutput, "%s: the scratch cache %s stays: %v\n", CohereCheckName, cache,
			removeError)
	}
	for _, name := range []string{scratchBinary, scratchOutput} {
		file := filepath.Join(scratch, name)
		if removeError := os.Remove(file); removeError != nil && !errors.Is(removeError, fs.ErrNotExist) {
			// Ignored: a log that can't be written loses only what a person reads.
			fmt.Fprintf(stepContext.StandardOutput, "%s: the scratch file %s stays: %v\n", CohereCheckName, file,
				removeError)
		}
	}
	if removeError := os.Remove(scratch); removeError != nil {
		// Ignored: a log that can't be written loses only what a person reads.
		fmt.Fprintf(stepContext.StandardOutput, "%s: the scratch directory %s stays: %v\n", CohereCheckName, scratch,
			removeError)
	}
}

// countedNoun is the noun that agrees with a count, singular for one.
func countedNoun(count int, one string, many string) string {
	if count == 1 {
		return one
	}
	return many
}
