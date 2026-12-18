package catalog

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/renames"
)

// checkScriptPath is the catalog's checker, which the whole gate runs over every main: each entry's patch applied, its
// tests run, and the bug required to be caught.
const checkScriptPath = patchesDirectory + "/check.sh"

// CheckScriptName is the Catalog step's name, as the report, explain and --step say it.
const CheckScriptName = "Catalog"

// CheckScriptDescription says what verify's Catalog step checks.
const CheckScriptDescription = "the bug catalog's " + checkScriptPath + " parses as bash (bash -n); runs only when " +
	steward.VariableBaseCommit + " is set and the change touches a path under " + patchesDirectory

// CheckScriptInputs are what the Catalog step reads, for a listing to key it on: the checker alone, at the candidate,
// as run.py's catalogInputs declared it for the fast gate. Which changes run it is the change's paths' to say, and
// never part of its verdict.
var CheckScriptInputs = gate.Inputs{Packages: []string{}, Paths: []string{checkScriptPath}}

// bashSaidLine is a line bash -n says of a script read on its standard input, `bash: line <n>: <what>`; the name
// before it is bash's own, and may be a path.
var bashSaidLine = regexp.MustCompile(`^[^:]*: line (\d+): (.+)$`)

// CheckScript is verify's Catalog step, run.py's fast catalog phase: when the change touches a path under
// go/command/steward/catalog/bugs, at its base path or its candidate path, bash -n reads the candidate's check.sh, and
// each line bash says it can't parse is a red on that line, since the whole gate runs the script on every main and a
// script that doesn't parse there catches no bug. A candidate without the script is a red too. A change that touches
// nothing under go/command/steward/catalog/bugs ends Skipped. Every path there runs it, a little wider than run.py's
// catalog rule, whose earlier inert rules took the catalog's notes and logs, so a change to those costs one bash -n
// more.
//
// The script is read from the candidate's commit, never the checkout, and handed to bash on its standard input, so
// bash reads no file of the machine's. Anything that keeps the step from judging (a change it can't read, a bash that
// won't run) is a refusal, never a red.
func CheckScript(stepContext *steward.Context) error {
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
	if !CheckScriptAsked(changes) {
		return steward.Skip("no catalog path in this change")
	}
	script, isFile, scriptError := fileAt(git, change.Candidate, checkScriptPath)
	if scriptError != nil {
		return steward.Refuse(
			fmt.Sprintf("%s can't be read at %s: %v", checkScriptPath, change.Candidate, scriptError),
		)
	}
	if !isFile {
		return failScript(
			stepContext,
			"the candidate holds no "+checkScriptPath+" for the whole gate to run",
			[]report.Finding{{
				File: new(checkScriptPath),
				Rule: "CatalogScriptMissing",
				Message: "the candidate holds no file here, and the whole gate runs it over every main: put it back, " +
					"or retire the catalog in a change of its own",
			}},
		)
	}
	result, runError := stepContext.RunTool(steward.Tool{
		Name:          "bash",
		Arguments:     []string{"-n"},
		StandardInput: bytes.NewReader(script),
	})
	if runError != nil {
		return steward.Refuse(fmt.Sprintf("bash -n couldn't run over %s: %v", checkScriptPath, runError))
	}
	// Ignored: a log that can't be written loses only what a person reads, since the report holds every finding.
	fmt.Fprintf(stepContext.StandardOutput, "%s: bash -n %s exited %d\n", CheckScriptName, checkScriptPath,
		result.ExitCode)
	switch {
	case result.ExitCode == 0:
		return nil
	case result.ExitCode < 0:
		return steward.Refuse(fmt.Sprintf("bash -n over %s was stopped by a signal before it judged", checkScriptPath))
	}
	return failScript(
		stepContext,
		"the bug catalog's "+checkScriptPath+" doesn't parse as bash, so the whole gate can't run it over main; "+
			"fix it in this landing",
		syntaxFindings(result.Output),
	)
}

// CheckScriptAsked says the change gives the Catalog step work: it touches a path under
// go/command/steward/catalog/bugs, at its base path or its candidate path. The step ends Skipped when it doesn't, and
// the units listing leaves the step out.
func CheckScriptAsked(changes []gate.ChangedPath) bool {
	return slices.ContainsFunc(changes, touchesCatalog)
}

// touchesCatalog says a changed path is under go/command/steward/catalog/bugs, at its base path or its candidate path.
func touchesCatalog(changed gate.ChangedPath) bool {
	return strings.HasPrefix(changed.BasePath, patchesDirectory+"/") ||
		strings.HasPrefix(changed.CandidatePath, patchesDirectory+"/")
}

// fileAt is the bytes of the regular file commit holds at filePath; isFile is false when it holds none there, or
// holds a link, a directory or a submodule.
func fileAt(git renames.Git, commit string, filePath string) (content []byte, isFile bool, readError error) {
	output, listError := git(nil, "ls-tree", "-z", "--full-tree", commit, "--", filePath)
	if listError != nil {
		return nil, false, listError
	}
	entry := strings.TrimSuffix(string(output), "\x00")
	if entry == "" {
		return nil, false, nil
	}
	// `<mode> <type> <object>\t<path>`
	description, _, found := strings.Cut(entry, "\t")
	words := strings.Fields(description)
	if !found || len(words) != 3 {
		return nil, false, fmt.Errorf("git ls-tree printed %q, not a tree entry", entry)
	}
	if words[1] != "blob" || words[0] == "120000" {
		return nil, false, nil
	}
	contents, blobsError := gate.ReadBlobs(git, []string{words[2]})
	if blobsError != nil {
		return nil, false, blobsError
	}
	content, read := contents[words[2]]
	if !read {
		return nil, false, fmt.Errorf("git cat-file gave no contents for %s", filePath)
	}
	return content, true, nil
}

// syntaxFindings is a red for each line of the script bash -n says it can't parse, with the first thing bash says of
// it; one red naming the script alone, with all bash said, when bash names no line.
func syntaxFindings(said []byte) []report.Finding {
	var findings []report.Finding
	seen := map[uint64]bool{}
	for line := range strings.Lines(string(said)) {
		fields := bashSaidLine.FindStringSubmatch(strings.TrimRight(line, "\r\n"))
		if fields == nil {
			continue
		}
		number, numberError := strconv.ParseUint(fields[1], 10, 64)
		if numberError != nil || seen[number] {
			continue
		}
		seen[number] = true
		findings = append(findings, report.Finding{
			File: new(checkScriptPath),
			Line: new(number),
			Rule: "CatalogScriptSyntax",
			Message: "bash can't parse it: " + fields[2] + "; fix the syntax, since the whole gate runs it over " +
				"every main",
		})
	}
	if len(findings) > 0 {
		return findings
	}
	words := strings.TrimSpace(string(said))
	if words == "" {
		words = "it said nothing"
	}
	return []report.Finding{{
		File:    new(checkScriptPath),
		Rule:    "CatalogScriptSyntax",
		Message: "bash -n failed over it: " + words + "; fix the syntax, since the whole gate runs it over every main",
	}}
}

// failScript records each red and fails the step once with message, naming them all.
func failScript(stepContext *steward.Context, message string, reds []report.Finding) error {
	lines := make([]string, 0, len(reds))
	for _, finding := range reds {
		place := *finding.File
		if finding.Line != nil {
			place = fmt.Sprintf("%s:%d", place, *finding.Line)
		}
		lines = append(lines, place+": "+finding.Message)
		if findingError := stepContext.Finding(finding); findingError != nil {
			return findingError
		}
	}
	return stepContext.Fail(report.Failure{
		Message: message,
		Lines:   lines,
		Rerun:   new("bash -n " + checkScriptPath),
	})
}
