package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/a_check"
	"github.com/system-inc/adamic/go/command/steward/adaptation"
	"github.com/system-inc/adamic/go/command/steward/admission_delta"
	"github.com/system-inc/adamic/go/command/steward/catalog"
	"github.com/system-inc/adamic/go/command/steward/cohere_check"
	"github.com/system-inc/adamic/go/command/steward/darwin"
	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/go_checks"
	"github.com/system-inc/adamic/go/command/steward/mutants"
	"github.com/system-inc/adamic/go/command/steward/whole_suite"
	"github.com/system-inc/adamic/go/command/steward/workers"
)

// unitsCommand lists the units a planner keys for a change, as run.py's `--list-units --with-inputs` listed its phases:
// one JSON line for each verify step the change gives work, with what the step reads (unitLine).
const unitsCommand = "units"

// stepUnit is what the units listing reads of one verify step beyond its name: what it reads, and for a step that
// runs only for some changes, the question it asks of the change, the same one the step's own Skip answers.
type stepUnit struct {
	// inputs are the step's exported Inputs.
	inputs gate.Inputs
	// asked says the change gives the step work. Nil for a step that runs for every change.
	asked func(change gate.Change, changes []gate.ChangedPath) (bool, error)
}

// integrateRoadUnit is the Box and Tests steps as the units listing reads them: they read nothing the line keys, and
// no change asks them, since they run on Loom's integrate road alone, Box reading the box Adamic's whole suite runs
// on and Tests running it, and the line's runs, which run the tests as units of their own, are never a Land, a Proof
// or a Fill.
var integrateRoadUnit = stepUnit{
	inputs: gate.Inputs{
		Packages: []string{},
		Paths:    []string{},
		Note:     "reads nothing the line keys: it runs on Loom's integrate road, never on the line",
	},
	asked: func(gate.Change, []gate.ChangedPath) (bool, error) { return false, nil },
}

// stepUnits are the verify steps that declare their inputs or run only for some changes, by name. A verify step not
// here is listed for every change, keyed on the whole tree (undeclaredInputs).
var stepUnits = map[string]stepUnit{
	go_checks.BuildName: {inputs: go_checks.BuildInputs},
	go_checks.VetName:   {inputs: go_checks.VetInputs},
	darwin.VetName:      {inputs: darwin.VetInputs},
	cohere_check.CohereCheckName: {
		inputs: cohere_check.CohereCheckInputs,
		asked: func(_ gate.Change, changes []gate.ChangedPath) (bool, error) {
			return cohere_check.CohereCheckAsked(changes), nil
		},
	},
	catalog.CheckScriptName: {
		inputs: catalog.CheckScriptInputs,
		asked: func(_ gate.Change, changes []gate.ChangedPath) (bool, error) {
			return catalog.CheckScriptAsked(changes), nil
		},
	},
	catalog.ApplyName:   {inputs: catalog.ApplyInputs, asked: catalog.ApplyAsked},
	workers.WorkersName: {inputs: workers.WorkersInputs, asked: workers.WorkersAsked},
	a_check.ACheckName:  {inputs: a_check.ACheckInputs, asked: a_check.ACheckAsked},
	darwin.DarwinName:   {inputs: darwin.DarwinInputs, asked: darwin.DarwinAsked},
	mutants.MutantsName: {inputs: mutants.MutantsInputs, asked: mutants.MutantsAsked},
	admission_delta.AdmissionDeltaName: {
		inputs: admission_delta.AdmissionDeltaInputs,
		asked:  admission_delta.AdmissionDeltaAsked,
	},
	adaptation.AdaptationName: {inputs: adaptation.AdaptationInputs, asked: adaptation.AdaptationAsked},
	whole_suite.BoxName:       integrateRoadUnit,
	whole_suite.TestsName:     integrateRoadUnit,
}

// undeclaredInputs are what a step that declares no Inputs is keyed on: the whole tree, as run.py's treeInputs keyed
// a phase it couldn't bound.
var undeclaredInputs = gate.Inputs{
	Packages: []string{},
	Paths:    []string{"."},
	Note:     "the step declares no inputs yet, so it is keyed on the whole tree",
}

// runUnits is the units command: the change from its arguments and the runner's variables (readUnitsChange), and a line
// for each unit of it (listUnits) on standard output.
func runUnits(arguments []string, environment steward.Environment) error {
	change, changeError := readUnitsChange(arguments, environment)
	if changeError != nil {
		return changeError
	}
	lines, listError := listUnits(environment.WorkingDirectory, change)
	if listError != nil {
		return listError
	}
	var text strings.Builder
	for _, line := range lines {
		encoded, encodeError := json.Marshal(line)
		if encodeError != nil {
			return encodeError
		}
		text.Write(encoded)
		text.WriteString("\n")
	}
	_, writeError := io.WriteString(environment.StandardOutput, text.String())
	return writeError
}

// readUnitsChange reads the change the units command lists, from run.py's flags for it: --base, `STEWARD_BASE` when
// not given, and --sha, `STEWARD_CANDIDATE` when not given and the checkout's `HEAD` when neither is. Each is resolved
// to its full commit name in the checkout's repository, as the runner hands them to verify. With no base there is no
// change to list, and the command is refused rather than guess one such as `HEAD^`.
func readUnitsChange(arguments []string, environment steward.Environment) (gate.Change, error) {
	usage := unitsCommand + " takes [--base <revision>] [--sha <revision>]"
	flags := flag.NewFlagSet(unitsCommand, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	base := flags.String("base", "", "the base the change is listed against, "+steward.VariableBase+" when not given")
	candidate := flags.String(
		"sha",
		"",
		"the candidate, "+steward.VariableCandidate+" when not given and the checkout's HEAD when neither is",
	)
	if parseError := flags.Parse(arguments); parseError != nil {
		return gate.Change{}, fmt.Errorf("%w; %s", parseError, usage)
	}
	if flags.NArg() > 0 {
		return gate.Change{}, fmt.Errorf("%s, and was also given %s", usage, strings.Join(flags.Args(), " "))
	}
	if *base == "" {
		*base = environment.Variables[steward.VariableBase]
	}
	if *base == "" {
		return gate.Change{}, errors.New(
			"no --base was given and " + steward.VariableBase + " is unset, so there is no change to list",
		)
	}
	if *candidate == "" {
		*candidate = environment.Variables[steward.VariableCandidate]
	}
	if *candidate == "" {
		*candidate = "HEAD"
	}
	change := gate.Change{Repository: environment.WorkingDirectory}
	var resolveError error
	if change.Base, resolveError = resolveCommit(change, *base); resolveError != nil {
		return gate.Change{}, resolveError
	}
	if change.Candidate, resolveError = resolveCommit(change, *candidate); resolveError != nil {
		return gate.Change{}, resolveError
	}
	return change, nil
}

// resolveCommit is the full name of the commit revision names in the change's repository.
func resolveCommit(change gate.Change, revision string) (string, error) {
	if strings.HasPrefix(revision, "-") {
		return "", fmt.Errorf("%q is no revision: it would read as an option", revision)
	}
	output, resolveError := change.Git()(nil, "rev-parse", "--verify", revision+"^{commit}")
	if resolveError != nil {
		return "", fmt.Errorf("%s names no commit: %w", revision, resolveError)
	}
	return strings.TrimSpace(string(output)), nil
}

// listUnits is a line for each step of verify, as projectAt declares it for the tree at root, that the change gives
// work, in verify's order: a step with an asked question is listed only when it answers yes, and every other step
// always. A step's inputs are its stepUnits entry's, or undeclaredInputs for a step with none. Anything that keeps the
// listing from reading the change, or a step's question from being answered, is an error: a listing that left a step
// out because it couldn't ask would key a change without it.
func listUnits(root string, change gate.Change) ([]unitLine, error) {
	project, projectError := projectAt(root)
	if projectError != nil {
		return nil, projectError
	}
	changes, changesError := gate.ReadChangedPaths(change.Git(), change.Base, change.Candidate)
	if changesError != nil {
		return nil, fmt.Errorf("the paths %s changes from %s can't be read: %w", change.Candidate, change.Base,
			changesError)
	}
	var lines []unitLine
	for _, step := range project.Verify.Steps {
		unit, declared := stepUnits[step.Name]
		if !declared {
			lines = append(lines, unitLine{Unit: step.Name, Inputs: sortedInputs(undeclaredInputs)})
			continue
		}
		if unit.asked != nil {
			asked, askedError := unit.asked(change, changes)
			if askedError != nil {
				return nil, fmt.Errorf("%s can't say whether the change gives it work: %w", step.Name, askedError)
			}
			if !asked {
				continue
			}
		}
		lines = append(lines, unitLine{Unit: step.Name, Inputs: sortedInputs(unit.inputs)})
	}
	return lines, nil
}

// sortedInputs are inputs with their packages and paths sorted and each held once, as run.py's phaseInputs printed
// them, in lists of their own, so nothing a listing does moves a step's declaration.
func sortedInputs(inputs gate.Inputs) gate.Inputs {
	sorted := inputs
	sorted.Packages = slices.Compact(slices.Sorted(slices.Values(inputs.Packages)))
	sorted.Paths = slices.Compact(slices.Sorted(slices.Values(inputs.Paths)))
	if sorted.Packages == nil {
		sorted.Packages = []string{}
	}
	if sorted.Paths == nil {
		sorted.Paths = []string{}
	}
	return sorted
}
