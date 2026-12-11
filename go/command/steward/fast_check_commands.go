package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/darwin"
	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/plan"
)

// The census door's commands, which Loom's planner runs on a submitted change in place of run.py's
// `--list-units --fast-check <verdict>` and `--fast-check-darwin-vet`, each printing what that flag printed and exiting
// as it exited, since Loom reads each by its exit and its line on standard error (adamic-loom planner/phases.go
// listUnits, planner/fastcheck.go DarwinVet.run): exit 0 passed; fastCheckRefusedExitCode with one fastCheckRefused
// line, the change's own red; fastCheckCouldntRunExitCode with one fastCheckCouldntRun line, the check's own failure,
// which never refuses the change. An argument that doesn't read is refused as every project command refuses one, exit
// 2 without either line, which Loom reads as its own error.

// fastCheckRefusedExitCode is the fast check's exit for a change it refuses, run.py's RefusalExit.
const fastCheckRefusedExitCode = 3

// fastCheckCouldntRunExitCode is the fast check's exit when it couldn't judge the change, run.py's
// FastCheckCantRunExit.
const fastCheckCouldntRunExitCode = 2

// fastCheckRefused and fastCheckCouldntRun open the fast check's line on standard error for each exit, the why after
// them.
const (
	fastCheckRefused    = "refused: "
	fastCheckCouldntRun = "fast check couldn't run: "
)

// darwinVetInputsSeconds is the name the verdict's seconds give the darwin vet's inputs, as run.py's did.
const darwinVetInputsSeconds = "darwinVetInputs"

// darwinVetRefused opens the darwin vet's refusal after fastCheckRefused, as run.py's did, so the census's line says
// which check refused.
const darwinVetRefused = "darwin-vet: "

// runFastCheck is the fast-check command, run in the checkout of the candidate: Plan's checks over the change
// (plan.FastCheck), then whether it meets the darwin vet's inputs (darwin.VetInputsMet), with the verdict written to
// --verdict whatever the exit, its darwinVet needed until the check says otherwise, so a check that never finished
// asks for the vet and never waives it. A check that couldn't run wins over the reds, as Plan's step ends refused
// over failed, since the change was judged only in part. argumentsError is an argument that didn't read, which the
// caller refuses as every project command refuses one.
func runFastCheck(
	arguments []string,
	environment steward.Environment,
	tools projectCommandTools,
) (exitCode int, argumentsError error) {
	read, readError := readFastCheckArguments(arguments)
	if readError != nil {
		return 0, readError
	}
	root := environment.WorkingDirectory
	verdictPath := read.verdict
	if !filepath.IsAbs(verdictPath) {
		verdictPath = filepath.Join(root, verdictPath)
	}
	verdict := fastCheckVerdict{Version: 1, DarwinVet: "needed", Seconds: map[string]float64{}}
	couldntRun := func(why string) int {
		// Ignored: the exit already says the check couldn't run, and a verdict that can't be written then says no more.
		_ = writeFastCheckVerdict(verdictPath, verdict)
		// Ignored: the exit code already says the check couldn't run, and standard error is the only place left.
		fmt.Fprintln(environment.StandardError, fastCheckCouldntRun+oneLine(why))
		return fastCheckCouldntRunExitCode
	}
	change, changeError := readFastCheckChange(read, environment)
	if changeError != nil {
		return couldntRun(changeError.Error()), nil
	}
	head, headError := resolveCommit(change, "HEAD")
	if headError != nil {
		return couldntRun(headError.Error()), nil
	}
	if head != change.Candidate {
		return couldntRun(fmt.Sprintf("%s is checked out at %s, not at %s, and the checks read the checkout's files",
			root, head, change.Candidate)), nil
	}
	checked, checkError := plan.FastCheck(root, change)
	if checkError != nil {
		return couldntRun(checkError.Error()), nil
	}
	maps.Copy(verdict.Seconds, checked.Seconds)
	changes, changesError := gate.ReadChangedPaths(change.Git(), change.Base, change.Candidate)
	if changesError != nil {
		return couldntRun(fmt.Sprintf("the paths %s changes from %s can't be read: %v", change.Candidate, change.Base,
			changesError)), nil
	}
	started := time.Now()
	if !darwin.VetInputsMet(root, change, changes, tools.darwinGoList(root)) {
		verdict.DarwinVet = "unneeded"
	}
	verdict.Seconds[darwinVetInputsSeconds] = math.Round(time.Since(started).Seconds()*1000) / 1000
	if writeError := writeFastCheckVerdict(verdictPath, verdict); writeError != nil {
		return couldntRun(fmt.Sprintf("the verdict couldn't be written: %v", writeError)), nil
	}
	if refusal := checked.Refusal(); refusal != "" {
		return couldntRun(refusal), nil
	}
	if len(checked.Reds) > 0 {
		// Ignored: the exit code already says the change is refused, and standard error is the only place left.
		fmt.Fprintln(environment.StandardError, fastCheckRefused+strings.Join(checked.Reds, "\n"))
		return fastCheckRefusedExitCode, nil
	}
	return 0, nil
}

// readFastCheckArguments reads the fast-check command's arguments: --verdict, which it needs, and --base and --sha.
func readFastCheckArguments(arguments []string) (fastCheckArguments, error) {
	usage := fastCheckCommand + " takes --verdict <path> [--base <revision>] [--sha <revision>]"
	flags := flag.NewFlagSet(fastCheckCommand, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	verdict := flags.String("verdict", "", "the file the verdict is written to")
	base := flags.String("base", "", "the base the change is checked against, "+steward.VariableBase+" when not given")
	candidate := flags.String(
		"sha",
		"",
		"the candidate, "+steward.VariableCandidate+" when not given and the checkout's HEAD when neither is",
	)
	if parseError := flags.Parse(arguments); parseError != nil {
		return fastCheckArguments{}, fmt.Errorf("%w; %s", parseError, usage)
	}
	if flags.NArg() > 0 {
		return fastCheckArguments{}, fmt.Errorf("%s, and was also given %s", usage, strings.Join(flags.Args(), " "))
	}
	if *verdict == "" {
		return fastCheckArguments{}, fmt.Errorf("no --verdict names the file the verdict is written to; %s", usage)
	}
	return fastCheckArguments{verdict: *verdict, base: *base, candidate: *candidate}, nil
}

// readFastCheckChange is the change the fast check judges: --base, `STEWARD_BASE` when not given, and --sha,
// `STEWARD_CANDIDATE` when not given and the checkout's `HEAD` when neither is, each resolved to its full commit name
// in the checkout's repository. With no base there is no change to check.
func readFastCheckChange(read fastCheckArguments, environment steward.Environment) (gate.Change, error) {
	base := read.base
	if base == "" {
		base = environment.Variables[steward.VariableBase]
	}
	if base == "" {
		return gate.Change{}, fmt.Errorf(
			"no --base was given and %s is unset, so there is no change to check", steward.VariableBase)
	}
	candidate := read.candidate
	if candidate == "" {
		candidate = environment.Variables[steward.VariableCandidate]
	}
	if candidate == "" {
		candidate = "HEAD"
	}
	change := gate.Change{Repository: environment.WorkingDirectory}
	var resolveError error
	if change.Base, resolveError = resolveCommit(change, base); resolveError != nil {
		return gate.Change{}, resolveError
	}
	if change.Candidate, resolveError = resolveCommit(change, candidate); resolveError != nil {
		return gate.Change{}, resolveError
	}
	return change, nil
}

// writeFastCheckVerdict writes verdict to path as one JSON object on a line of its own.
func writeFastCheckVerdict(path string, verdict fastCheckVerdict) error {
	encoded, encodeError := json.Marshal(verdict)
	if encodeError != nil {
		return encodeError
	}
	return os.WriteFile(path, append(encoded, '\n'), 0o644)
}

// runFastCheckDarwinVet is the fast-check-darwin-vet command, run in the checkout of the candidate: the darwin vet's
// door flavor (darwin.FastCheckVet) over the checkout, which must be at --sha, `STEWARD_CANDIDATE` when not given and
// `HEAD` when neither is. It prints its seconds on standard output as one JSON line, {"seconds": n}, whatever the
// exit, as run.py's `--fast-check-darwin-vet` did; a diagnostic in a package refuses the change with darwinVetRefused
// and the vet's lines, and anything that judged nothing is a check that couldn't run. argumentsError is an argument
// that didn't read, which the caller refuses as every project command refuses one.
func runFastCheckDarwinVet(
	arguments []string,
	environment steward.Environment,
	tools projectCommandTools,
) (exitCode int, argumentsError error) {
	usage := fastCheckDarwinVetCommand + " takes [--sha <revision>]"
	flags := flag.NewFlagSet(fastCheckDarwinVetCommand, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	candidate := flags.String(
		"sha",
		"",
		"the commit the checkout holds, "+steward.VariableCandidate+" when not given and HEAD when neither is",
	)
	if parseError := flags.Parse(arguments); parseError != nil {
		return 0, fmt.Errorf("%w; %s", parseError, usage)
	}
	if flags.NArg() > 0 {
		return 0, fmt.Errorf("%s, and was also given %s", usage, strings.Join(flags.Args(), " "))
	}
	if *candidate == "" {
		*candidate = environment.Variables[steward.VariableCandidate]
	}
	if *candidate == "" {
		*candidate = "HEAD"
	}
	root := environment.WorkingDirectory
	started := time.Now()
	problems, vetError := darwin.FastCheckVet(root, *candidate, tools.darwinGoList(root))
	// Ignored: Loom reads the exit and standard error, and the seconds are a person's to read.
	fmt.Fprintf(environment.StandardOutput, "{\"seconds\": %.1f}\n", time.Since(started).Seconds())
	if vetError != nil {
		// Ignored: the exit code already says the vet couldn't run, and standard error is the only place left.
		fmt.Fprintln(environment.StandardError, fastCheckCouldntRun+oneLine(vetError.Error()))
		return fastCheckCouldntRunExitCode, nil
	}
	if len(problems) > 0 {
		// Ignored: the exit code already says the change is refused, and standard error is the only place left.
		fmt.Fprintln(environment.StandardError, fastCheckRefused+darwinVetRefused+strings.Join(problems, "\n"))
		return fastCheckRefusedExitCode, nil
	}
	return 0, nil
}

// oneLine is words said over several lines as one, each line trimmed and joined by "; ", since a couldn't-run is
// one line.
func oneLine(words string) string {
	var lines []string
	for line := range strings.Lines(words) {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	return strings.Join(lines, "; ")
}
