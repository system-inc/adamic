package darwin

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/internal/compiler_census"
)

// VetName is the DarwinVet step's name, as the report, explain and --step say it.
const VetName = "DarwinVet"

// offlineFlagName is OfflineFlag's name, spelled without its dashes.
const offlineFlagName = "offline"

// VetDescription says what verify's DarwinVet step checks.
const VetDescription = "go vet of the darwin build (GOOS=darwin GOARCH=arm64, cgo off) over the pool Mac's leg " +
	"(" + legPattern + " and the compilers its tests build) and every package holding a darwin-only file, which no " +
	"linux build compiles; a vet that fails with no diagnostic, such as on a module the cache lacks, refuses the " +
	"step rather than failing the change; with --" + offlineFlagName + ", no module is fetched"

// VetInputs are what DarwinVet reads, for a listing to key it on: the darwin build's closure of the leg, of the
// compilers the compiler map names for it and of each darwin-only file's package, with the root's module files. A
// listing under the linux build never sees a darwin-only file, so until a listing lists the darwin build it keys the
// step on the whole tree, as run.py's darwin-vet keyed on the whole tree whenever its listing couldn't be computed.
var VetInputs = gate.Inputs{
	Packages: []string{},
	Paths:    []string{"."},
	Note: "reads the darwin build's closure of " + legPattern + ", the compilers " + compiler_census.MapPath +
		" names for it and each darwin-only file's package, with go.mod, go.sum, go.work and go.work.sum; keyed on " +
		"the whole tree, since a linux listing never sees a darwin-only file",
}

// OfflineFlag is verify's switch for the door's DarwinVet (run.py's --fast-check-darwin-vet): go fetches no module
// (`GOPROXY=off`), so a change's go.mod never has the machine fetch anything, and a module the machine's cache lacks
// is go's own setup failure, which refuses the step and never fails the change.
var OfflineFlag = steward.Flag{
	Name: offlineFlagName,
	Help: "fetch no Go module: DarwinVet reads every module from this machine's module cache, and a module it " +
		"lacks refuses the step rather than failing the change",
}

// vetVariables are the darwin vet's build, as run.py's darwinVetEnvironment (#gmrwkze, Adamic Loom's ruling): the
// pool Mac's `GOOS` and `GOARCH`, with cgo off, since the standard library's cgo on darwin needs a darwin C toolchain
// no linux box has, and no Go file under go/internal/apple carries a cgo constraint or imports C, so the files it
// compiles are the leg's (J-75vvc8r on Nov 21: the same answer for add69cbc59 as a Mac's).
var vetVariables = []string{"GOOS=darwin", "GOARCH=arm64", "CGO_ENABLED=0"}

// offlineVariables are what OfflineFlag adds to vetVariables, as run.py's fastCheckGoEnvironment: no module proxy.
var offlineVariables = []string{"GOPROXY=off"}

// findingRule is the rule a DarwinVet finding carries: a problem go vet names in the darwin build.
const findingRule = "DarwinVet"

// Vet is verify's DarwinVet step, run.py's darwin-vet: go vet -json of the darwin build (vetVariables) over the
// leg's packages and every darwin-only file's (vetPatterns), so a darwin-only file that doesn't compile is the
// change's red where it lands (#gmrwkze: add69cbc59 moved native's API, go/internal/apple/witness_test.go kept calling
// it, and main landed green, since no linux unit compiles a `//go:build darwin` file). Each diagnostic is a finding
// at its file and line, and any fails the step. With OfflineFlag it is the door's flavor (vet).
func Vet(stepContext *steward.Context) error {
	_, offline := stepContext.Flag(offlineFlagName)
	return vet(stepContext, offline)
}

// vet is Vet in the flavor offline names, go run through steward's RunTool. Both read the vet's diagnostics apart
// from the rest of what go says (vetDiagnostics), since -json prints an analyzer's finding apart and exits 0 with it.
// A go that fails with no diagnostic is refused in either flavor, never red (Adamic Loom's ruling, as run.py's
// darwinVetRefusal read the door's): it failed before it judged the change, such as on a module the cache lacks, a
// go.mod past this machine's go, a package that didn't load or a cache it can't write, and a tool that won't judge is
// the machine's to fix. The door's flavor differs only in fetching no module (`GOPROXY=off`). Packages that can't be
// listed, or a go that can't be run, refuse either flavor too.
//
// The tree vetted is the one the step judges, since go vet reads its files: the change's copy, go run inside it
// (gate.InJudgedTree), its darwin-only files listed from the change's commit in its repository (changeOfTree).
func vet(stepContext *steward.Context, offline bool) error {
	change, changeError := changeOfTree(stepContext)
	if changeError != nil {
		return changeError
	}
	return gate.InJudgedTree(stepContext, func(root string) error {
		return vetTree(stepContext, change, root, offline)
	})
}

// changeOfTree is the commit the step's tree holds and the repository that holds it, read as the library reads them
// with no base needed: STEWARD_CHANGE_COMMIT, or the checkout's `HEAD`, in STEWARD_GIT_REPOSITORY's repository, or the
// checkout's. Change.Base is left empty. A commit that can't be named is a refusal.
func changeOfTree(stepContext *steward.Context) (gate.Change, error) {
	change := gate.Change{Repository: stepContext.WorkingDirectory}
	if repository := stepContext.GitRepository(); repository != nil {
		change.Repository = *repository
		// A relative STEWARD_GIT_REPOSITORY is read from the project's root, as the library reads it.
		if !filepath.IsAbs(change.Repository) {
			change.Repository = filepath.Join(stepContext.WorkingDirectory, change.Repository)
		}
	}
	commit, named := stepContext.ChangeCommit()
	if !named {
		return gate.Change{}, steward.Refuse(steward.VariableChangeCommit + " is unset and the checkout's HEAD " +
			"can't be read, so there is no tree to vet")
	}
	change.Candidate = commit
	return change, nil
}

// vetTree is vet's work in the tree at root, every tool it runs meanwhile running there.
func vetTree(stepContext *steward.Context, change gate.Change, root string, offline bool) error {
	patterns, patternsError := vetPatterns(root, change.Git(), change.Candidate)
	if patternsError != nil {
		return steward.Refuse(fmt.Sprintf("the darwin vet's packages can't be listed, so nothing was vetted: %v",
			patternsError))
	}
	variables := slices.Clone(vetVariables)
	if offline {
		variables = append(variables, offlineVariables...)
	}
	words := strings.Join(variables, " ")
	ran, runError := stepContext.RunTool(steward.Tool{
		Name:      "go",
		Arguments: append([]string{"vet", "-json"}, patterns...),
		Variables: toolVariables(variables),
		UnderTest: true,
	})
	if runError != nil {
		if stepContext.Err() != nil {
			return runError
		}
		return steward.Refuse(fmt.Sprintf("go vet of the darwin build (%s) didn't run: %v", words, runError))
	}
	// RunTool has already said what go said on the step's standard error, the root taken out of it.
	output := string(ran.Output)
	// Ignored: a log that can't be written loses only what a person reads, since the report holds every finding.
	fmt.Fprintf(stepContext.StandardOutput, "%s: go vet -json in the darwin build (%s), exit %d, over %s\n", VetName,
		words, ran.ExitCode, strings.Join(patterns, " "))
	diagnostics, unjudged := readVet(output, ran.ExitCode, words)
	if len(diagnostics) > 0 {
		rerun := "go tool steward verify --step " + VetName
		if offline {
			rerun += " --" + offlineFlagName
		}
		lines, findingError := writeFindings(stepContext, diagnostics, gate.Roots(root), words)
		if findingError != nil {
			return findingError
		}
		return stepContext.Fail(report.Failure{
			Message: fmt.Sprintf("go vet of the darwin build (%s) found %d %s in code no linux build compiles; fix "+
				"each where it is named, since the pool Mac's leg builds it", words, len(diagnostics),
				countedNoun(len(diagnostics), "problem", "problems")),
			Lines: lines,
			Rerun: new(rerun),
		})
	}
	if unjudged == "" {
		return nil
	}
	return steward.Refuse(unjudged)
}

// readVet is what go vet -json's output and exit code say: the diagnostics it reported in a package
// (vetDiagnostics), and, when it reported none, unjudged, why go failed before it judged the change, "" when it
// passed. A go that exits other than 0, or an analyzer that fails, with no diagnostic judged nothing. words are the
// build's variables, as a refusal names them.
func readVet(output string, exitCode int, words string) (diagnostics []vetDiagnostic, unjudged string) {
	diagnostics, analyzerFailures := vetDiagnostics(output)
	if len(diagnostics) > 0 || (exitCode == 0 && len(analyzerFailures) == 0) {
		return diagnostics, ""
	}
	said := strings.Join(analyzerFailures, "\n")
	if said == "" {
		said = output
	}
	return nil, fmt.Sprintf("go vet of the darwin build (%s) exited %d with no diagnostic in a package, so it "+
		"failed before it judged the change, such as on a module this machine's cache doesn't hold: %s", words,
		exitCode, firstLines(said))
}

// toolVariables are what go vet runs with, laid over the run's own: the gate's (gate.Variables), then each of
// entries, `NAME=value`.
func toolVariables(entries []string) map[string]string {
	variables := gate.Variables("")
	for _, entry := range entries {
		name, value, _ := strings.Cut(entry, "=")
		variables[name] = value
	}
	return variables
}

// writeFindings records each of diagnostics as a finding, at its file, line and column when its position names a file
// of the tree at roots (gate.Place), and in its words otherwise, and is each one as a line for the failure.
func writeFindings(
	stepContext *steward.Context,
	diagnostics []vetDiagnostic,
	roots []string,
	words string,
) ([]string, error) {
	lines := []string{}
	for _, diagnostic := range diagnostics {
		finding := report.Finding{
			Rule:    findingRule,
			Message: diagnostic.message + ", in the darwin build (" + words + ")",
		}
		if file, line, column, placed := gate.Place(diagnostic.position, roots); placed {
			finding.File, finding.Line, finding.Column = new(file), new(line), new(column)
		} else {
			finding.Message = diagnostic.position + ": " + finding.Message
		}
		lines = append(lines, diagnosticLine(diagnostic, roots))
		if findingError := stepContext.Finding(finding); findingError != nil {
			return nil, findingError
		}
	}
	return report.FailureLines(lines), nil
}

// firstLinesKept is how many of go's lines a refusal says.
const firstLinesKept = 5

// firstLines is text's first firstLinesKept lines that aren't blank, each trimmed, joined with "; " for a one-line
// refusal; "nothing said" for none.
func firstLines(text string) string {
	kept := []string{}
	for line := range strings.Lines(text) {
		if trimmed := strings.TrimSpace(line); trimmed != "" && len(kept) < firstLinesKept {
			kept = append(kept, trimmed)
		}
	}
	if len(kept) == 0 {
		return "nothing said"
	}
	return strings.Join(kept, "; ")
}

// countedNoun is the noun that agrees with a count, singular for one.
func countedNoun(count int, one string, many string) string {
	if count == 1 {
		return one
	}
	return many
}
