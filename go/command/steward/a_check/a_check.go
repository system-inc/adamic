// Package a_check is verify's ACheck step, run.py's a-check phase: each .a program the change adds or edits outside
// every Go package, run through stage 0's front end with an adamic built from the candidate, and held to the promise
// its first line makes. The extension promises proven types wherever the file sits, so a program no package's tests
// judge is judged here.
package a_check

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/outcomes"
	"github.com/system-inc/adamic/go/internal/apple_imports"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// ACheckName is the ACheck step's name, as the report, explain and --step say it.
const ACheckName = "ACheck"

// ACheckDescription says what verify's ACheck step checks.
const ACheckDescription = "each .a program the change adds or edits outside every Go package keeps its first " +
	"line's promise through stage 0's front end (adamic c, built from the tree): it checks clean, or it is refused " +
	"or a type error exactly as a `// a-check:` first line says; runs only when " + steward.VariableBaseCommit +
	" is set and the change touches such a program that no `a-check-exempt` glob of the base's " +
	reads_lines.ExecutorsPath + " names"

// ACheckInputs are what ACheck reads, for a listing to key it on: the whole tree, as run.py's a-check phase was keyed,
// since adamic is built from ./go/command/adamic's closure and a program may import files outside its directory. The
// exemptions are the change's, and a deleted program's package is read at the base.
var ACheckInputs = gate.Inputs{
	Packages:  []string{},
	Paths:     []string{"."},
	ReadsBase: true,
	Note: "adamic is built from ./go/command/adamic's closure, and a program's imports are read wherever they lead; " +
		"the base's " + reads_lines.ExecutorsPath + " gives the exemptions",
}

// adamicPackage is the command the step builds to check each program with.
const adamicPackage = "./go/command/adamic"

// scratchBinary is the one file the step's scratch directory holds: the adamic it builds.
const scratchBinary = "adamic"

// goPosition is one line go build prints about a place in a Go file: its position, `<file>:<line>:<column>`, and
// what it says there.
var goPosition = regexp.MustCompile(`^(\S+\.go:\d+:\d+): (.+)$`)

// ACheck is verify's ACheck step, run.py's a-check phase. Each path the change adds or edits that ends .a and that no
// Go package owns at the candidate (the package of its directory, or the nearest above it short of the root, as
// run.py's packageOwner and Plan's coverage find it) is a program to check, unless an `a-check-exempt <glob>` line of
// the change's executors.txt names it, which is said as a note. The exemptions are policy, read as the change records
// them, since its own steward judges it; a change that edits them is held by the review of its guarded paths on Loom's
// integrate road. A .a the change deletes is a note, since nothing is left to check.
//
// For the programs left it builds adamic into a scratch directory (`go build -o <scratch>/adamic ./go/command/adamic`,
// with the gate's variables) and runs `adamic c <program>` from the root on each, in path order, reading what it says
// on standard error as run.py's aCheckOutcome reads it: exit 0, or a "can't lower ... yet" stop, is checked clean;
// then a refusal (`Adamic 0.1 refuses`), a type error (` error TS`), or any other failure. A program whose first line
// is `// a-check: refused <rule>` must be refused naming the rule, one whose first line is
// `// a-check: type error <code>` must be that type error, and any other must check clean. Each program that breaks
// its promise is a red, a Finding at the place adamic names, or at its first line when that line made the promise.
//
// A program adamic stops at load because this box has no darwin platform (the typed platform stop, exit
// platform.MissingExitCode, read through outcomes) whose imports reach apple/ (go/internal/apple_imports: neither key
// alone grants it) is darwin's, judged by judgeDarwinPrograms on a pool Mac's darwin leg record. A change that gives
// the step no work ends Skipped. An executors.txt that doesn't parse is the change's red; a change that can't be read,
// an adamic whose build fails naming no place in the tree, or one that won't start, is a refusal.
func ACheck(stepContext *steward.Context) error {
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
	selected, selectError := askedWork(change, changes)
	if selectError != nil {
		return selectError
	}
	for _, note := range selected.notes {
		if findingError := stepContext.Finding(note); findingError != nil {
			return findingError
		}
	}
	if !selected.asked() {
		return steward.Skip("no .a program outside a Go package for adamic c to check in this change")
	}
	rerun := fmt.Sprintf("%s=%s go tool steward verify --step %s", steward.VariableBaseCommit, change.Base,
		ACheckName)
	// adamic is the change's code, built and run as the thing under test in the change's tree (gate.InJudgedTree).
	return gate.InJudgedTree(stepContext, func(root string) error {
		return checkPrograms(stepContext, change, selected, root, rerun)
	})
}

// checkPrograms is ACheck's work in the change's tree at root, every tool it runs meanwhile running there: adamic
// built into a scratch directory, then `adamic c` on each selected program, each promise held.
func checkPrograms(
	stepContext *steward.Context,
	change gate.Change,
	selected selection,
	root string,
	rerun string,
) error {
	scratch, scratchError := os.MkdirTemp("", "steward-a-check-")
	if scratchError != nil {
		return steward.Refuse(fmt.Sprintf("no scratch directory for the adamic it builds: %v", scratchError))
	}
	defer removeScratch(stepContext, scratch)
	adamic := filepath.Join(scratch, scratchBinary)
	if buildError := buildAdamic(stepContext, adamic, root, rerun); buildError != nil {
		return buildError
	}
	graph := apple_imports.New(selected.candidate.holdsFile, selected.candidate.readFile)
	var reds []report.Finding
	var darwinPrograms []report.Finding
	for _, checked := range selected.programs {
		ran, runError := checkProgram(stepContext, adamic, checked.path)
		if runError != nil {
			return runError
		}
		said := string(ran.Output)
		if reading, _ := outcomes.Read(outcomes.Adamic, ran.ExitCode, said); reading == outcomes.NotNow {
			reaches, reachError := graph.Reaches(checked.path)
			if reachError != nil {
				return steward.Refuse(fmt.Sprintf("the imports of %s can't be read from %s: %v", checked.path,
					change.Candidate, reachError))
			}
			if reaches {
				darwinPrograms = append(darwinPrograms, darwinFinding(checked.path, said))
				continue
			}
		}
		if red, broken := brokenPromise(checked, ran.ExitCode, said); broken {
			reds = append(reds, red)
		}
	}
	darwinReds, darwinError := judgeDarwinPrograms(stepContext, darwinPrograms)
	reds = append(reds, darwinReds...)
	if len(reds) > 0 {
		return fail(stepContext, reds, report.Failure{
			Message: fmt.Sprintf("%d of the change's .a programs outside a Go package break the promise their first "+
				"line makes through adamic c; fix each finding's program, or its first line when the program is "+
				"meant to fail that way", len(reds)),
			Rerun: new(rerun),
		})
	}
	return darwinError
}

// darwinRecordMissing opens the reason of a refusal over darwin programs no darwin leg record judges, the fixed token
// the Darwin step's refusal opens with too, so a runner reads both the same way.
const darwinRecordMissing = "darwinRecordMissing:"

// judgeDarwinPrograms judges the darwin programs, each by the Finding that says adamic stopped it at load, from what a
// pool Mac's darwin leg recorded of adamic c on it, and answers the reds and the error the step ends with. The record's
// reader is the Darwin step's port, which isn't built yet, so no record is read here: each program's Finding is said,
// and the step is refused with a reason opening darwinRecordMissing and naming every program, since a darwin record
// missing is never NotNow (Adamic Loom's ruling) and a red beside it still fails the step.
func judgeDarwinPrograms(stepContext *steward.Context, programs []report.Finding) ([]report.Finding, error) {
	if len(programs) == 0 {
		return nil, nil
	}
	var names []string
	for _, finding := range programs {
		if findingError := stepContext.Finding(finding); findingError != nil {
			return nil, findingError
		}
		if finding.File != nil {
			names = append(names, *finding.File)
		}
	}
	return nil, steward.Refuse(fmt.Sprintf("%s %s: adamic c stopped each at load, since this box has no darwin "+
		"platform, and a pool Mac's darwin leg record judges it, which no step reads yet", darwinRecordMissing,
		strings.Join(names, ", ")))
}

// buildAdamic builds ./go/command/adamic to binary with the gate's variables, in the tree at root. A build that fails
// naming places in the tree's Go files is a red, a Finding at each, since the change broke the compiler it is checked
// with; one that names none failed before it judged the change, as on a module this box's cache lacks, and is refused.
func buildAdamic(stepContext *steward.Context, binary string, root string, rerun string) error {
	built, buildError := stepContext.RunTool(steward.Tool{
		Name:      "go",
		Arguments: []string{"build", "-o", binary, adamicPackage},
		Variables: gate.Variables(""),
		UnderTest: true,
	})
	if buildError != nil {
		if stepContext.Err() != nil {
			return buildError
		}
		return steward.Refuse(fmt.Sprintf("go build %s couldn't be run, so nothing was judged: %v", adamicPackage,
			buildError))
	}
	said(stepContext, "go build "+adamicPackage, built.ExitCode)
	if !built.Failed() {
		return nil
	}
	findings := buildFindings(string(built.Output), gate.Roots(root))
	if len(findings) == 0 {
		return steward.Refuse(fmt.Sprintf("go build %s exited %d naming no place in the tree, so it failed before "+
			"it judged the change, as on a module this box's cache lacks: %s", adamicPackage, built.ExitCode,
			lastLines(built.Lines())))
	}
	return fail(stepContext, findings, report.Failure{
		Message: fmt.Sprintf("go build %s failed, so no .a program can be checked; fix each place it names",
			adamicPackage),
		Lines: built.Lines(),
		Rerun: new(rerun),
	})
}

// checkProgram runs `adamic c <program>` from the root with the gate's variables, keeping what it says on standard
// error alone, as run.py read it: on standard output it prints the C program it lowered. An adamic that won't start
// is refused, since the step built it a moment before; one a signal stopped judged nothing, and a box with more room
// may judge it, so it is NotNow. A step whose deadline passed answers the deadline's own error, so the run reads a
// timeout.
func checkProgram(stepContext *steward.Context, adamic string, program string) (steward.ToolResult, error) {
	words := "adamic c " + program
	ran, runError := stepContext.RunTool(steward.Tool{
		Name:           adamic,
		Arguments:      []string{"c", program},
		Variables:      gate.Variables(""),
		StandardOutput: io.Discard,
		UnderTest:      true,
	})
	if runError != nil {
		if stepContext.Err() != nil {
			return ran, runError
		}
		return ran, steward.Refuse(fmt.Sprintf("%s couldn't be run, so nothing was judged: %v", words, runError))
	}
	said(stepContext, words, ran.ExitCode)
	if ran.ExitCode == -1 {
		return ran, steward.NotNow(fmt.Sprintf("a signal stopped %s before it judged, as a box out of memory does: "+
			"%s; a box with more room can judge it", words, lastLines(ran.Lines())))
	}
	return ran, nil
}

// darwinFinding is the Finding on a darwin program adamic stopped at load, saying why it isn't judged here.
func darwinFinding(program string, said string) report.Finding {
	return report.Finding{
		File: new(program),
		Rule: "DarwinProgram",
		Message: fmt.Sprintf("adamic c stopped it at load, since this box has no darwin platform (%s), and its "+
			"imports reach apple/, so it is darwin's: a pool Mac's darwin leg record of adamic c on it judges it, "+
			"and no step reads that record yet",
			firstLine(said)),
	}
}

// buildFindings are the Findings of every line of go build's output that names a place in a file of the tree at
// roots, read by gate.Place. A position that names no file of the tree, such as a dependency's, is no place.
func buildFindings(output string, roots []string) []report.Finding {
	findings := []report.Finding{}
	for line := range strings.SplitSeq(output, "\n") {
		parts := goPosition.FindStringSubmatch(strings.TrimSuffix(line, "\r"))
		if parts == nil {
			continue
		}
		file, lineNumber, columnNumber, placed := gate.Place(parts[1], roots)
		if !placed {
			continue
		}
		findings = append(findings, report.Finding{
			File:    new(file),
			Line:    new(lineNumber),
			Column:  new(columnNumber),
			Rule:    "ACheckBuild",
			Message: parts[2],
		})
	}
	return findings
}

// fail records each red and fails the step once with failure.
func fail(stepContext *steward.Context, reds []report.Finding, failure report.Failure) error {
	for _, finding := range reds {
		if findingError := stepContext.Finding(finding); findingError != nil {
			return findingError
		}
	}
	return stepContext.Fail(failure)
}

// said writes a line on the step's output saying how a command exited, for a person reading the log.
func said(stepContext *steward.Context, words string, exitCode int) {
	// Ignored: a log that can't be written loses only what a person reads, since the report holds every finding.
	fmt.Fprintf(stepContext.StandardOutput, "%s: %s exited %d\n", ACheckName, words, exitCode)
}

// lastLinesKept is how many of a tool's last lines a refusal says.
const lastLinesKept = 8

// lastLines is the last of a tool's lines in one line, "nothing said" when there are none.
func lastLines(lines []string) string {
	if len(lines) == 0 {
		return "nothing said"
	}
	return strings.Join(lines[max(0, len(lines)-lastLinesKept):], "; ")
}

// removeScratch removes the step's scratch directory and the adamic it holds, each by its name. One it can't remove
// is said on the step's output, since a file left behind in the temporary directory changes no verdict.
func removeScratch(stepContext *steward.Context, scratch string) {
	binary := filepath.Join(scratch, scratchBinary)
	if removeError := os.Remove(binary); removeError != nil && !errors.Is(removeError, fs.ErrNotExist) {
		// Ignored: a log that can't be written loses only what a person reads.
		fmt.Fprintf(stepContext.StandardOutput, "%s: the scratch file %s stays: %v\n", ACheckName, binary,
			removeError)
	}
	if removeError := os.Remove(scratch); removeError != nil {
		// Ignored: a log that can't be written loses only what a person reads.
		fmt.Fprintf(stepContext.StandardOutput, "%s: the scratch directory %s stays: %v\n", ACheckName, scratch,
			removeError)
	}
}
