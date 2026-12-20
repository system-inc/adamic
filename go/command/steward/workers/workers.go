// Package workers is verify's Workers step, run.py's workers phase: Platforms' Cloudflare Workers judged by their own
// scripts on Node, with an adamic built from the candidate, and the workerd-only measurement harnesses under
// go/performance/workers checked for syntax, whenever the change touches a path the change's executor rules give to
// either.
package workers

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/gate/executors"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// WorkersName is the Workers step's name, as the report, explain and --step say it.
const WorkersName = "Workers"

// WorkersDescription says what verify's Workers step checks.
const WorkersDescription = "the Cloudflare Workers' scripts pass on Node with an adamic built from the tree " +
	"(go/tests/workers/compute/verify.mjs, go/tests/workers/replay-all.mjs, " +
	"go/tests/workers/compute/verify-handler.mjs, and verify-url.mjs when the transport changes), and each changed " +
	"go/performance/workers script parses (node --check); runs only when " +
	steward.VariableBaseCommit + " is set and the change touches a path its own " + reads_lines.ExecutorsPath +
	" gives to workers or bench-workers"

// WorkersInputs are what Workers reads, for a listing to key it on: the whole tree, as run.py's workers phase was
// keyed, since the scripts read what they will at run time and adamic is built from ./go/command/adamic's closure.
// Which changes run it is the change's executor rules' to say, and never part of its verdict.
var WorkersInputs = gate.Inputs{
	Packages: []string{},
	Paths:    []string{"."},
	Note: "the workers' scripts and their run-time reads are not yet bounded, and adamic is built from " +
		"./go/command/adamic's closure",
}

// The workers' scripts the suite runs, in run.py's order, from the root.
const (
	verifyScript        = "go/tests/workers/compute/verify.mjs"
	replayAllScript     = "go/tests/workers/replay-all.mjs"
	verifyHandlerScript = "go/tests/workers/compute/verify-handler.mjs"
	verifyUrlScript     = "go/tests/workers/compute/verify-url.mjs"
)

// adamicPackage is the command the suite builds for verify-handler.mjs to run.
const adamicPackage = "./go/command/adamic"

// scratchBinary is the one file the step's scratch directory holds: the adamic it builds.
const scratchBinary = "adamic"

// nodeQuiet is the flag every workers script runs under, as run.py runs them: Node's warning that a feature is
// experimental says nothing of the change.
const nodeQuiet = "--disable-warning=ExperimentalWarning"

// goPosition is one line go build prints about a place in a Go file: its position, `<file>:<line>:<column>`, and
// what it says there.
var goPosition = regexp.MustCompile(`^(\S+\.go:\d+:\d+): (.+)$`)

// nodePlace is the first line node --check prints over a script it can't parse: the script's path, then the line.
var nodePlace = regexp.MustCompile(`^(.+):(\d+)$`)

// nodeError is the line node prints naming the error, such as `SyntaxError: Unexpected token '}'`.
var nodeError = regexp.MustCompile(`^[A-Za-z]*Error: .+$`)

// Workers is verify's Workers step, run.py's workers phase. Each path the change touches, at its base path and its
// candidate path, goes to the first executor rule of the change's executors.txt whose glob fits it, as run.py's cover
// sends it; the rules are policy, read as the change records them, and a change to them is held by the review of
// its guarded paths on Loom's integrate road. For a workers path it
// builds adamic into a scratch directory (`go build -o <scratch>/adamic ./go/command/adamic`, with the gate's
// variables) and runs, from the root, `node go/tests/workers/compute/verify.mjs`, `node
// go/tests/workers/replay-all.mjs` and `node go/tests/workers/compute/verify-handler.mjs <adamic>`, and `node
// go/tests/workers/compute/verify-url.mjs` when the change touches the transport (go/tests/workers/replay.mjs or
// verify-url.mjs itself); a change to executors.txt runs the suite too when the change's rules name workers. For each
// bench-workers path the candidate holds it runs `node --check <path>`. Everything runs in that order and stops at the
// first red, as run.py's did.
//
// A script that exits other than 0 is the change's red, a Finding on the script with node's last words; a bench
// script that doesn't parse is red at the line node names. A change that gives the step no work ends Skipped. A Node
// this box can't run, or a script a signal stopped, is NotNow, since a box with Node 24 (tools.txt's node) can judge
// it, and never a red. An executors.txt that doesn't parse is the change's red; a change that can't be read, or an
// adamic whose build fails naming no place in the tree, is a refusal.
func Workers(stepContext *steward.Context) error {
	change, changeError := gate.ReadChange(stepContext)
	if changeError != nil {
		return changeError
	}
	policy, found, policyError := gate.ReadPolicy(change, reads_lines.ExecutorsPath, executors.Parse)
	if policyError != nil {
		return policyError
	}
	if !found {
		if deletedError := gate.RefuseDeletedPolicy(change, reads_lines.ExecutorsPath); deletedError != nil {
			return deletedError
		}
		return steward.Skip("the change holds no " + reads_lines.ExecutorsPath + ", so no rule gives a path to workers")
	}
	changes, changesError := gate.ReadChangedPaths(change.Git(), change.Base, change.Candidate)
	if changesError != nil {
		return steward.Refuse(
			fmt.Sprintf("the paths %s changes from %s can't be read: %v", change.Candidate, change.Base, changesError),
		)
	}
	work := selectWork(policy, changes)
	if work.empty() {
		return steward.Skip("no workers or bench-workers path in this change")
	}
	rerun := fmt.Sprintf("%s=%s go tool steward verify --step %s", steward.VariableBaseCommit, change.Base,
		WorkersName)
	// adamic and the scripts are the change's code, built and run as the thing under test in the change's tree
	// (gate.InJudgedTree).
	return gate.InJudgedTree(stepContext, func(root string) error {
		return runWork(stepContext, work, root, rerun)
	})
}

// runWork is Workers' work in the change's tree at root, every tool it runs meanwhile running there, in order, ending
// at the first red.
func runWork(stepContext *steward.Context, work selection, root string, rerun string) error {
	if work.suite {
		scratch, scratchError := os.MkdirTemp("", "steward-workers-")
		if scratchError != nil {
			return steward.Refuse(fmt.Sprintf("no scratch directory for the adamic it builds: %v", scratchError))
		}
		defer removeScratch(stepContext, scratch)
		adamic := filepath.Join(scratch, scratchBinary)
		if buildError := buildAdamic(stepContext, adamic, root, rerun); buildError != nil {
			return buildError
		}
		scripts := [][]string{{verifyScript}, {replayAllScript}, {verifyHandlerScript, adamic}}
		if work.verifyUrl {
			scripts = append(scripts, []string{verifyUrlScript})
		}
		for _, script := range scripts {
			if runError := runScript(stepContext, script, rerun); runError != nil {
				return runError
			}
		}
	}
	for _, checked := range work.syntaxChecked {
		if checkError := checkSyntax(stepContext, checked, rerun); checkError != nil {
			return checkError
		}
	}
	return nil
}

// buildAdamic builds ./go/command/adamic to binary with the gate's variables, as the thing under test in the tree at
// root. A build that fails naming places in the tree's Go files is a red, a Finding at each; one that names none failed
// before it judged the change, as on a module this box's cache lacks, and is refused.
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
		Message: fmt.Sprintf("go build %s failed, so the workers have no adamic to run; fix each place it names",
			adamicPackage),
		Lines: built.Lines(),
		Rerun: new(rerun),
	})
}

// runScript runs one workers script, its path then its arguments, from the root on Node. An exit other than 0 is a
// red on the script.
func runScript(stepContext *steward.Context, script []string, rerun string) error {
	words := "node " + strings.Join(script, " ")
	ran, runError := runNode(stepContext, words, append([]string{nodeQuiet}, script...))
	if runError != nil || !ran.Failed() {
		return runError
	}
	return fail(stepContext, []report.Finding{{
		File: new(script[0]),
		Rule: "WorkersScript",
		Message: fmt.Sprintf("%s exited %d: %s; run it from the root and fix what it says", words, ran.ExitCode,
			lastLines(ran.Lines())),
	}}, report.Failure{
		Message: words + " failed, so the Cloudflare Workers don't pass their own check; fix it in this landing",
		Lines:   ran.Lines(),
		Rerun:   new(rerun),
	})
}

// checkSyntax runs node --check over one bench-workers script. A script node can't parse is a red at the line node
// names, or on the script when it names none.
func checkSyntax(stepContext *steward.Context, script string, rerun string) error {
	words := "node --check " + script
	ran, runError := runNode(stepContext, words, []string{"--check", script})
	if runError != nil || !ran.Failed() {
		return runError
	}
	return fail(stepContext, []report.Finding{syntaxFinding(script, ran)}, report.Failure{
		Message: words + " failed: the harness doesn't parse, and a harness that can't run times nothing; fix it " +
			"in this landing",
		Lines: ran.Lines(),
		Rerun: new(rerun),
	})
}

// runNode runs node with arguments from the root, with the gate's variables, as the thing under test, and says how it
// exited. A node this box can't run, or one a signal stopped, judged nothing here and another box may judge it, so
// either is NotNow; and a step whose deadline passed answers the deadline's own error, so the run reads a timeout.
func runNode(stepContext *steward.Context, words string, arguments []string) (steward.ToolResult, error) {
	ran, runError := stepContext.RunTool(steward.Tool{
		Name:      "node",
		Arguments: arguments,
		Variables: gate.Variables(""),
		UnderTest: true,
	})
	if runError != nil {
		if stepContext.Err() != nil {
			return ran, runError
		}
		return ran, steward.NotNow(fmt.Sprintf("%s couldn't be run on this box, so nothing was judged: %v; a box "+
			"with Node 24, as go/command/steward/policy/tools.txt's node line has it, can judge it", words, runError))
	}
	said(stepContext, words, ran.ExitCode)
	if ran.ExitCode == -1 {
		return ran, steward.NotNow(fmt.Sprintf("a signal stopped %s before it judged, as a box out of memory does: "+
			"%s; a box with more room can judge it", words, lastLines(ran.Lines())))
	}
	return ran, nil
}

// syntaxFinding is the red for a script node --check couldn't parse, saying node's error: at the line node names, on a
// line of its own as `<path>:<line>`, its path the script's under the root or the script's path as given, and on the
// script alone when node names no line.
func syntaxFinding(script string, ran steward.ToolResult) report.Finding {
	finding := report.Finding{File: new(script), Rule: "BenchWorkersSyntax"}
	what := ""
	for line := range strings.SplitSeq(string(ran.Output), "\n") {
		trimmed := strings.TrimSuffix(line, "\r")
		if place := nodePlace.FindStringSubmatch(trimmed); place != nil && finding.Line == nil &&
			(place[1] == script || strings.HasSuffix(place[1], "/"+script)) {
			if number, numberError := strconv.ParseUint(place[2], 10, 64); numberError == nil && number > 0 {
				finding.Line = new(number)
			}
		}
		if what == "" && nodeError.MatchString(trimmed) {
			what = trimmed
		}
	}
	if what == "" {
		what = "node --check exited " + strconv.Itoa(ran.ExitCode) + ": " + lastLines(ran.Lines())
	}
	finding.Message = "node can't parse it: " + what + "; fix the syntax, since a harness that can't run times nothing"
	return finding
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
			Rule:    "WorkersBuild",
			Message: parts[2],
		})
	}
	return findings
}

// fail records each red and fails the step once with failure, its lines led by the reds' places.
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
	fmt.Fprintf(stepContext.StandardOutput, "%s: %s exited %d\n", WorkersName, words, exitCode)
}

// lastLinesKept is how many of a tool's last lines a finding or a refusal says.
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
		fmt.Fprintf(stepContext.StandardOutput, "%s: the scratch file %s stays: %v\n", WorkersName, binary,
			removeError)
	}
	if removeError := os.Remove(scratch); removeError != nil {
		// Ignored: a log that can't be written loses only what a person reads.
		fmt.Fprintf(stepContext.StandardOutput, "%s: the scratch directory %s stays: %v\n", WorkersName, scratch,
			removeError)
	}
}
