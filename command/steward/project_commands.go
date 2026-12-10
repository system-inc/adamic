package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/command/steward/closure"
	"github.com/system-inc/adamic/command/steward/darwin"
	"github.com/system-inc/adamic/command/steward/records"
	"github.com/system-inc/adamic/command/steward/renames"
	"github.com/system-inc/adamic/compiler/toolchain"
	"github.com/system-inc/adamic/internal/compiler_census"
)

// Adamic's own commands beside the library's five standard commands, as cohere's steward has lay-only beside its own.
// The steward library at v0.9.2 holds a closed set of standard commands (verify, measure, release, generate, explain)
// and no way for a project to add one, so main reads these words before it hands the arguments to steward.Run. Each
// prints a listing and judges nothing: verify's Renames and Records steps are where a listing becomes a finding.
const (
	closureCommand = "closure"
	renamesCommand = "renames"
	recordsCommand = "records"
)

// The census door's commands (fast_check_commands.go), which judge a submitted change and exit as run.py's flags did
// rather than printing a listing: fast-check, Plan's checks and whether the darwin vet's inputs are met, with a verdict
// file, as `--list-units --fast-check <verdict>`; fast-check-darwin-vet, the darwin vet's door flavor, as
// `--fast-check-darwin-vet`. Loom asks a tree for them only when its steward declares them, the line below holding each
// as `= "<name>"`.
const (
	fastCheckCommand          = "fast-check"
	fastCheckDarwinVetCommand = "fast-check-darwin-vet"
)

// refusedExitCode is the contract's exit code for Refused: the command judged nothing, an argument or an input it
// couldn't read.
const refusedExitCode = 2

// projectCommandTools are what the project commands read the tree through, handed in so a test stands in for what it
// doesn't build a repository for.
type projectCommandTools struct {
	// printClosure writes the closure of the tree at root to output.
	printClosure func(root string, output io.Writer) error
	// darwinGoList is the go the darwin-paths command lists the darwin leg's closure with, in the checkout at root.
	darwinGoList func(root string) darwin.GoList
	// compilerMap derives the compiler map of the checkout at root, for the compiler-dependencies command.
	compilerMap func(root string) (compiler_census.CompilerMap, error)
	// listPackages lists, in the checkout at root, the directory of each package the patterns name or depend on, and
	// each file one embeds, for the unread command.
	listPackages func(root string, patterns []string) (directories []string, embedded []string, listError error)
}

// realProjectCommandTools are the tools main runs the project commands with.
var realProjectCommandTools = projectCommandTools{
	printClosure: closure.Print,
	darwinGoList: machineGoList,
	compilerMap:  compiler_census.Map,
	listPackages: listStepPackages,
}

// runProjectCommand runs the project command arguments name, and answers its exit code. isProjectCommand is false when
// the first argument names none of them, and the arguments are then steward.Run's.
func runProjectCommand(
	arguments []string,
	environment steward.Environment,
	tools projectCommandTools,
) (exitCode int, isProjectCommand bool) {
	if len(arguments) == 0 {
		return 0, false
	}
	refuse := func(problem error) int {
		// Ignored: the exit code already reports the refusal, and standard error is the only place left to say why.
		fmt.Fprintf(environment.StandardError, "steward %s: refused: %v\n", arguments[0], problem)
		return refusedExitCode
	}
	switch arguments[0] {
	case closureCommand:
		if len(arguments) > 1 {
			return refuse(
				fmt.Errorf("closure takes no arguments, and was given %s", strings.Join(arguments[1:], " ")),
			), true
		}
		printError := tools.printClosure(environment.WorkingDirectory, environment.StandardOutput)
		if printError != nil {
			return refuse(printError), true
		}
		return 0, true
	case renamesCommand:
		revisions, revisionsError := readRevisions(arguments[0], arguments[1:], environment)
		if revisionsError != nil {
			return refuse(revisionsError), true
		}
		git := renames.CommandGit(environment.WorkingDirectory, toolchain.GitEnvironment())
		listing, listError := renames.List(git, revisions.base, revisions.candidate)
		if listError != nil {
			return refuse(listError), true
		}
		if writeError := writeRenames(environment.StandardOutput, revisions, listing); writeError != nil {
			return refuse(writeError), true
		}
		return 0, true
	case recordsCommand:
		revisions, revisionsError := readRevisions(arguments[0], arguments[1:], environment)
		if revisionsError != nil {
			return refuse(revisionsError), true
		}
		listing, listError := records.List(environment.WorkingDirectory, revisions.base, revisions.candidate)
		if listError != nil {
			return refuse(listError), true
		}
		if writeError := listing.Write(environment.StandardOutput, records.Classes); writeError != nil {
			return refuse(writeError), true
		}
		return 0, true
	case unitsCommand:
		if unitsError := runUnits(arguments[1:], environment); unitsError != nil {
			return refuse(unitsError), true
		}
		return 0, true
	case darwinPathsCommand:
		if pathsError := runDarwinPaths(arguments[1:], environment, tools); pathsError != nil {
			return refuse(pathsError), true
		}
		return 0, true
	case darwinAPathsCommand:
		if pathsError := runDarwinAPaths(arguments[1:], environment); pathsError != nil {
			return refuse(pathsError), true
		}
		return 0, true
	case compilerDependenciesCommand:
		if mapError := runCompilerDependencies(arguments[1:], environment, tools); mapError != nil {
			return refuse(mapError), true
		}
		return 0, true
	case unreadCommand:
		if unreadError := runUnread(arguments[1:], environment, tools); unreadError != nil {
			return refuse(unreadError), true
		}
		return 0, true
	case copyPathsCommand:
		if pathsError := runCopyPaths(arguments[1:], environment); pathsError != nil {
			return refuse(pathsError), true
		}
		return 0, true
	case fastCheckCommand:
		checkExitCode, argumentsError := runFastCheck(arguments[1:], environment, tools)
		if argumentsError != nil {
			return refuse(argumentsError), true
		}
		return checkExitCode, true
	case fastCheckDarwinVetCommand:
		vetExitCode, argumentsError := runFastCheckDarwinVet(arguments[1:], environment, tools)
		if argumentsError != nil {
			return refuse(argumentsError), true
		}
		return vetExitCode, true
	case submitCommand:
		return runSubmit(arguments[1:], environment), true
	case followCommand:
		return runFollow(arguments[1:], environment), true
	case proveCommand:
		return runProve(arguments[1:], environment), true
	}
	return 0, false
}

// revisions are the base and candidate a listing command compares, each any revision git resolves to a commit.
type revisions struct {
	base      string
	candidate string
}

// readRevisions reads a listing command's --base and --candidate. The base defaults to STEWARD_BASE, the base a runner
// hands every command, and the candidate to the checkout's `HEAD`. With neither --base nor STEWARD_BASE there is
// nothing to compare against, and the command is refused rather than guess one such as `HEAD^`.
func readRevisions(command string, arguments []string, environment steward.Environment) (revisions, error) {
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	base := flags.String("base", "", "the base to compare against, "+steward.VariableBase+" when not given")
	candidate := flags.String("candidate", "HEAD", "the candidate the listing reads")
	if parseError := flags.Parse(arguments); parseError != nil {
		return revisions{}, fmt.Errorf("%w; %s takes [--base <revision>] [--candidate <revision>]", parseError, command)
	}
	if flags.NArg() > 0 {
		return revisions{}, fmt.Errorf(
			"%s takes [--base <revision>] [--candidate <revision>], and was also given %s",
			command,
			strings.Join(flags.Args(), " "),
		)
	}
	read := revisions{base: *base, candidate: *candidate}
	if read.base == "" {
		read.base = environment.Variables[steward.VariableBase]
	}
	if read.base == "" {
		return revisions{}, errors.New(
			"no --base was given and " + steward.VariableBase + " is unset, so there is no base to compare against",
		)
	}
	if read.candidate == "" {
		return revisions{}, errors.New("--candidate is empty, and names no revision")
	}
	return read, nil
}

// writeRenames writes the renames listing: a line naming the base, the candidate and the counts, every hit a line,
// then the hits in dated records and those the frozen list holds, which are not findings, each under a line of its
// own.
func writeRenames(output io.Writer, compared revisions, listing renames.Listing) error {
	var text strings.Builder
	fmt.Fprintf(&text, "renames %s..%s: %d moves, %d hits, %d in dated records, %d frozen\n", compared.base,
		compared.candidate, len(listing.Moves), len(listing.Hits), len(listing.RecordHits), len(listing.FrozenHits))
	for _, hit := range listing.Hits {
		fmt.Fprintln(&text, hit.String())
	}
	if len(listing.RecordHits) > 0 {
		fmt.Fprintln(&text, "in dated records, which keep naming the paths of their day:")
		for _, hit := range listing.RecordHits {
			fmt.Fprintln(&text, "  "+hit.String())
		}
	}
	if len(listing.FrozenHits) > 0 {
		fmt.Fprintln(
			&text,
			"frozen under "+renames.FrozenFolder+", which can't be respelled without rekeying the adapted tree:",
		)
		for _, hit := range listing.FrozenHits {
			fmt.Fprintln(&text, "  "+hit.String())
		}
	}
	_, writeError := io.WriteString(output, text.String())
	return writeError
}
