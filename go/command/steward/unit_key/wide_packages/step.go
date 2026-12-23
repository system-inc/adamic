package wide_packages

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/unit_key"
	"github.com/system-inc/adamic/go/tests/helpers/tracked"
)

// StepName is the WidePackages step's name, as the report, explain and --step say it.
const StepName = "WidePackages"

// StepDescription says what verify's WidePackages step checks.
const StepDescription = "no package's tests run again on every change: each start of a program in a test, or in " +
	"what it's built from, is one the build floor can read, or its package is excused in " + excusesPath +
	"; runs on every change, and without " + steward.VariableBaseCommit

// StepInputs are what WidePackages reads, for a listing to key it on: the whole tree, since the floor reads every
// package's Go, the scripts its tests start and which files the tree tracks.
var StepInputs = gate.Inputs{
	Packages: []string{},
	Paths:    []string{"."},
	Note:     "reads every package's Go and the scripts its tests start, and which files the tree tracks",
}

// The rules a WidePackages finding carries: a start the build floor can't read, and a package that needs no excuse.
const (
	unreadStartRule = "StartTheFloorCantRead"
	unexcusingRule  = "ExcuseNotNeeded"
)

// packagesNamed is how many of the packages a start runs again its finding names, before it counts the rest.
const packagesNamed = 5

// Step is verify's WidePackages step: every package with tests of the tree it judges read as the build floor reads it
// (Read), each start the floor can't read a finding at its file and line, and each package excused that needs no excuse
// one at the list. A package that couldn't be read is a refusal, since nothing then says what a change would run, but
// not where a start is red already. It needs no product and keeps no key.
func Step(stepContext *steward.Context) error {
	return judge(stepContext, Read, runsOnEveryChange)
}

// judge is Step with read reading the tree and excused the packages excused.
func judge(
	stepContext *steward.Context,
	read func(root string, run unit_key.Runner) ([]Package, error),
	excused map[string]string,
) error {
	return gate.InJudgedTree(stepContext, func(root string) error {
		run, runnerError := runnerIn(stepContext, root)
		if runnerError != nil {
			return runnerError
		}
		packages, readError := read(root, run)
		if readError != nil {
			if stepContext.Err() != nil {
				return stepContext.Err()
			}
			return steward.Refuse(fmt.Sprintf("the tree's packages couldn't be read, so nothing was judged: %v",
				readError))
		}
		if len(packages) == 0 {
			return steward.Refuse("the build floor read no package with tests, so nothing was judged")
		}
		return end(stepContext, len(packages), WrongWith(packages, excused))
	})
}

// end ends the step by what is wrong with its packages, count of them.
func end(stepContext *steward.Context, count int, wrong Wrong) error {
	// Ignored: a log that can't be written loses only what a person reads, since the report holds every finding.
	fmt.Fprintf(stepContext.StandardOutput, "%s: %d packages read, %d starts the build floor can't read, %d not read\n",
		StepName, count, len(wrong.Starts), len(wrong.Failed))
	var lines []string
	for _, start := range wrong.Starts {
		finding := report.Finding{
			File: new(start.Site.File),
			Line: new(uint64(start.Site.Line)),
			Rule: unreadStartRule,
			Message: fmt.Sprintf("%s in %s, %s: the build floor can't read this start, so a change to any file would "+
				"run %s again", start.Site.Call, start.Site.Function, start.Site.Why, named(start.RunsAgain)),
		}
		if findingError := stepContext.Finding(finding); findingError != nil {
			return findingError
		}
		lines = append(lines, start.Site.String())
	}
	if len(wrong.Starts) > 0 {
		lines = append(lines, strings.Split(howToWriteIt, "\n")...)
	}
	for _, importPath := range wrong.Unexcusing {
		finding := report.Finding{File: new(excusesPath), Rule: unexcusingRule, Message: unexcusing(importPath)}
		if findingError := stepContext.Finding(finding); findingError != nil {
			return findingError
		}
		lines = append(lines, finding.Message)
	}
	failed := strings.Join(wrong.Failed, "\n")
	if len(lines) == 0 {
		if failed != "" {
			return steward.Refuse(failed)
		}
		return nil
	}
	if failed != "" {
		// Ignored: as above.
		fmt.Fprintln(stepContext.StandardOutput, failed)
	}
	return stepContext.Fail(report.Failure{
		Message: fmt.Sprintf("%d starts the build floor can't read and %d excuses not needed: a package with such a "+
			"start runs again on every change to any file, so write each start as said below", len(wrong.Starts),
			len(wrong.Unexcusing)),
		Lines: report.FailureLines(lines),
		Rerun: new("go tool steward verify --step " + StepName),
	})
}

// named is importPaths in words, the first packagesNamed by name and the rest counted.
func named(importPaths []string) string {
	if len(importPaths) <= packagesNamed {
		return strings.Join(importPaths, ", ")
	}
	return fmt.Sprintf("%s and %d more packages", strings.Join(importPaths[:packagesNamed], ", "),
		len(importPaths)-packagesNamed)
}

// runnerIn is the runner unit_key reads the tree at root through, which the step's tools run in. The change's copy
// holds no `.git`, and git run in it would answer for whatever is around it, so what unit_key asks git is answered from
// the copy's own entries (tracked.Files, which gate.JudgedRoot lists). go runs as the step's tool.
//
// A copy is its commit, and a checkout is judged as it stands, so the status is always clean. The tree's object goes
// into keys, and the step keeps none, so the commit stands for it.
func runnerIn(stepContext *steward.Context, root string) (unit_key.Runner, error) {
	commit, isNamed := stepContext.ChangeCommit()
	if !isNamed {
		return nil, steward.Refuse(steward.VariableChangeCommit + " is unset and the checkout's HEAD can't be read, " +
			"so there is no tree to judge")
	}
	resolved, resolveError := filepath.EvalSymlinks(root)
	if resolveError != nil {
		return nil, steward.Refuse(fmt.Sprintf("the tree %s can't be found: %v", root, resolveError))
	}
	return func(directory string, name string, arguments ...string) ([]byte, error) {
		if directory != resolved {
			return nil, fmt.Errorf("%s was asked to run in %s, and the step runs it in the tree %s alone", name,
				directory, resolved)
		}
		if name == "go" {
			return goIn(stepContext, arguments)
		}
		switch command := name + " " + strings.Join(arguments, " "); command {
		case "git status --porcelain=v1 -z --untracked-files=no":
			return nil, nil
		case "git ls-files -s -z":
			return indexOf(root)
		case "git rev-parse --verify HEAD^{tree}":
			return []byte(commit + "\n"), nil
		default:
			return nil, fmt.Errorf("the step has no answer to %s", command)
		}
	}, nil
}

// indexOf is the tree at root as `git ls-files -s -z` lists its index.
func indexOf(root string) ([]byte, error) {
	entries, filesError := tracked.Files(root)
	if filesError != nil {
		return nil, filesError
	}
	var listing bytes.Buffer
	for _, entry := range entries {
		// Ignored: a buffer's write never fails.
		fmt.Fprintf(&listing, "%s %s 0\t%s\x00", entry.Mode, entry.Object, entry.Path)
	}
	return listing.Bytes(), nil
}

// goIn is what go prints on its standard output, run with arguments as the step's tool.
func goIn(stepContext *steward.Context, arguments []string) ([]byte, error) {
	var output bytes.Buffer
	ran, runError := stepContext.RunTool(steward.Tool{
		Name:           "go",
		Arguments:      arguments,
		Variables:      gate.Variables(""),
		StandardOutput: &output,
	})
	if runError != nil {
		return nil, fmt.Errorf("go %s couldn't be run: %w", strings.Join(arguments, " "), runError)
	}
	if ran.Failed() {
		return nil, fmt.Errorf("go %s exited %d: %s", strings.Join(arguments, " "), ran.ExitCode,
			strings.Join(ran.Lines(), "; "))
	}
	return output.Bytes(), nil
}
