package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os/exec"
	"strings"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/darwin"
	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// The darwin commands a hand writing a pool Mac's darwin leg record runs in a checkout at the record's tip, as run.py's
// `--darwin-paths-digest` and `--darwin-a-paths` were run: the darwinPaths the record names, the same digest the Darwin
// step matches the candidate by, and the .a files its aCheck must cover.
const (
	darwinPathsCommand  = "darwin-paths"
	darwinAPathsCommand = "darwin-a-paths"
)

// runDarwinPaths is the darwin-paths command: the change from its arguments and the runner's variables
// (readDarwinChange), and its candidate's darwinPaths (darwin.ReadPathsDigest), computed in the checkout, one line on
// standard output.
func runDarwinPaths(arguments []string, environment steward.Environment, tools projectCommandTools) error {
	change, changeError := readDarwinChange(darwinPathsCommand, arguments, environment)
	if changeError != nil {
		return changeError
	}
	root := environment.WorkingDirectory
	digest, digestError := darwin.ReadPathsDigest(change, root, tools.darwinGoList(root))
	if digestError != nil {
		return fmt.Errorf("no darwinPaths: %w", digestError)
	}
	_, writeError := io.WriteString(environment.StandardOutput, digest+"\n")
	return writeError
}

// runDarwinAPaths is the darwin-a-paths command: the change from its arguments and the runner's variables, and each .a
// file of its candidate a record's aCheck must cover (darwin.ReadAPaths), one a line on standard output.
func runDarwinAPaths(arguments []string, environment steward.Environment) error {
	change, changeError := readDarwinChange(darwinAPathsCommand, arguments, environment)
	if changeError != nil {
		return changeError
	}
	paths, pathsError := darwin.ReadAPaths(change)
	if pathsError != nil {
		return pathsError
	}
	var text strings.Builder
	for _, path := range paths {
		text.WriteString(path + "\n")
	}
	_, writeError := io.WriteString(environment.StandardOutput, text.String())
	return writeError
}

// readDarwinChange reads the change a darwin command names: --base, `STEWARD_BASE_COMMIT` when not given, whose
// executors.txt says which paths are darwin's, as the Darwin step reads the base's; and --sha, `STEWARD_CHANGE_COMMIT`
// when not given and the checkout's `HEAD` when neither is, the record's tip. Each is resolved to its full commit name
// in the checkout's repository. With no base there are no rules to digest by, and the command is refused rather than
// guess one.
func readDarwinChange(command string, arguments []string, environment steward.Environment) (gate.Change, error) {
	usage := command + " takes [--base <revision>] [--sha <revision>]"
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	base := flags.String("base", "", "the base whose executor rules name the darwin paths, "+steward.VariableBaseCommit+
		" when not given")
	candidate := flags.String(
		"sha",
		"",
		"the record's tip, "+steward.VariableChangeCommit+" when not given and the checkout's HEAD when neither is",
	)
	if parseError := flags.Parse(arguments); parseError != nil {
		return gate.Change{}, fmt.Errorf("%w; %s", parseError, usage)
	}
	if flags.NArg() > 0 {
		return gate.Change{}, fmt.Errorf("%s, and was also given %s", usage, strings.Join(flags.Args(), " "))
	}
	if *base == "" {
		*base = environment.Variables[steward.VariableBaseCommit]
	}
	if *base == "" {
		return gate.Change{}, errors.New("no --base was given and " + steward.VariableBaseCommit +
			" is unset, so no executor rules name the darwin paths")
	}
	if *candidate == "" {
		*candidate = environment.Variables[steward.VariableChangeCommit]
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

// machineGoList is darwin.GoList through the machine's go, run in root with toolchain's environment and the asked
// variables laid over it, for the darwin commands, which run outside a verify and so have no step's RunTool.
func machineGoList(root string) darwin.GoList {
	return func(arguments []string, variables map[string]string) (string, int, string, error) {
		command := toolchain.CommandIn(root, "go", arguments...)
		for name, value := range variables {
			// Later entries win, so each asked variable is laid over toolchain's.
			command.Env = append(command.Env, name+"="+value)
		}
		var standardOutput bytes.Buffer
		var standardError bytes.Buffer
		command.Stdout = &standardOutput
		command.Stderr = &standardError
		runError := command.Run()
		var exitError *exec.ExitError
		switch {
		case errors.As(runError, &exitError):
			return standardOutput.String(), exitError.ExitCode(), standardError.String(), nil
		case runError != nil:
			return "", -1, "", runError
		}
		return standardOutput.String(), 0, standardError.String(), nil
	}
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
