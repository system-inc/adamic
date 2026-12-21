package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/audit_reads"
	"github.com/system-inc/adamic/go/command/steward/closure"
	"github.com/system-inc/adamic/go/command/steward/darwin"
	"github.com/system-inc/adamic/go/command/steward/records"
	"github.com/system-inc/adamic/go/command/steward/renames"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// Adamic's own commands beside the library's standard ones, declared in the project (steward.Project.Commands), so
// describe and --help say them and the library refuses a run that sets a name the contract retired before any of them
// runs. Each prints a listing and judges nothing, verify's Renames and Records steps being where a listing becomes a
// finding, or is a mind's own tool with Loom (submit, follow, prove), the release workflow's, or the audit of a traced
// fill's reads against the unit keys (audit-reads).
const (
	closureCommand = "closure"
	renamesCommand = "renames"
	recordsCommand = "records"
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
	// auditKeys keys the checkout at root, at commit when one is given, for audit-reads to hold a trace's reads to.
	auditKeys func(root string, commit string) (audit_reads.Keys, error)
}

// realProjectCommandTools are the tools main runs the project commands with.
var realProjectCommandTools = projectCommandTools{
	printClosure: closure.Print,
	darwinGoList: machineGoList,
	auditKeys:    audit_reads.OpenKeys,
}

// The flags the project's own commands take, each as the command's own reader reads it.
var (
	baseFlag = steward.Flag{
		Name:       "base",
		TakesValue: true,
		Help:       "the base, " + steward.VariableBaseCommit + " when not given",
	}
	candidateFlag = steward.Flag{
		Name:       "candidate",
		TakesValue: true,
		Help:       "the candidate, the checkout's HEAD when not given",
	}
	shaFlag = steward.Flag{
		Name:       "sha",
		TakesValue: true,
		Help:       "the record's tip, " + steward.VariableChangeCommit + " when not given and HEAD when neither is",
	}
	taskFlag    = steward.Flag{Name: "task", TakesValue: true, Help: "the task the change finishes"}
	titleFlag   = steward.Flag{Name: "title", TakesValue: true, Help: "what the change does, or what the proof proves"}
	dryRunFlag  = steward.Flag{Name: "dry-run", Help: "check everything and push, post and ask nothing"}
	submitFlags = []steward.Flag{
		taskFlag,
		titleFlag,
		{Name: "branch", TakesValue: true, Help: "the branch to land, the checkout's when not given"},
		{Name: "parent", TakesValue: true, Help: "the change this one stacks on, by its id"},
		{Name: "supersedes", TakesValue: true, Help: "the change this one takes the place of, by its id"},
		{Name: "large", TakesValue: true, Help: "why a diff past the Queue's size bound is still one change"},
		{Name: "squash", Help: "land the branch as one commit, as the Queue always does"},
		{Name: "no-squash", Help: "refused: the Queue lands a branch only as one commit"},
		dryRunFlag,
	}
	proveFlags = []steward.Flag{
		taskFlag,
		titleFlag,
		{Name: "script", TakesValue: true, Help: "the script the commit tracks that the proof runs"},
		{Name: "at", TakesValue: true, Help: "the commit to prove, HEAD when not given"},
		{Name: "size", TakesValue: true, Help: "the least machine the proof runs on: H8, F16 or F64"},
		{Name: "ceiling", TakesValue: true, Help: "the longest the proof may run, 45m when not given"},
		{Name: "keep", TakesValue: true, Help: "a path of the tree the proof keeps when it ends"},
		dryRunFlag,
	}
	npmServedFlags = []steward.Flag{
		{Name: "version", TakesValue: true, Help: "the version every package must be served at"},
		{Name: "bound", TakesValue: true, Help: "how long to wait, 10m when not given"},
		{Name: "interval", TakesValue: true, Help: "how long between asks, 15s when not given"},
		{Name: "packages", TakesValue: true, Help: "the packages, by their names, joined by commas"},
	}
)

// changePositional is follow's one argument, a change's id.
var changePositional = steward.Positional{
	Name: "change",
	Help: "the change's id: chg_ and 26 lowercase base32 characters",
}

// projectCommands are Adamic's own commands, reading the tree through tools. Each hands its own reader the arguments
// the library parsed, as they were given (givenArguments), so a command reads its flags one way whoever launched it.
func projectCommands(tools projectCommandTools) []steward.ProjectCommand {
	return []steward.ProjectCommand{
		{
			Name:        closureCommand,
			Description: "every pin a machine must hold, as JSON",
			Run: refusing(closureCommand, nil, nil, func(_ []string, environment steward.Environment) error {
				return tools.printClosure(environment.WorkingDirectory, environment.StandardOutput)
			}),
		},
		{
			Name:        renamesCommand,
			Description: "every line still naming a path the change moved",
			Flags:       []steward.Flag{baseFlag, candidateFlag},
			Run:         refusing(renamesCommand, []steward.Flag{baseFlag, candidateFlag}, nil, runRenames),
		},
		{
			Name:        recordsCommand,
			Description: "every file a public push could read as data",
			Flags:       []steward.Flag{baseFlag, candidateFlag},
			Run:         refusing(recordsCommand, []steward.Flag{baseFlag, candidateFlag}, nil, runRecords),
		},
		{
			Name:        darwinPathsCommand,
			Description: "the darwinPaths a darwin leg's record names",
			Flags:       []steward.Flag{baseFlag, shaFlag},
			Run: refusing(darwinPathsCommand, []steward.Flag{baseFlag, shaFlag}, nil,
				func(arguments []string, environment steward.Environment) error {
					return runDarwinPaths(arguments, environment, tools)
				}),
		},
		{
			Name:        darwinAPathsCommand,
			Description: "the .a files a darwin record's aCheck covers",
			Flags:       []steward.Flag{baseFlag, shaFlag},
			Run:         refusing(darwinAPathsCommand, []steward.Flag{baseFlag, shaFlag}, nil, runDarwinAPaths),
		},
		{
			Name:        submitCommand,
			Description: "land the branch as one commit on main's tip through Loom's Queue",
			Flags:       submitFlags,
			Run:         exiting(submitFlags, nil, runSubmit),
		},
		{
			Name:        followCommand,
			Description: "where a change stands in Loom's Queue, and its newest run",
			Positionals: []steward.Positional{changePositional},
			Run:         exiting(nil, []steward.Positional{changePositional}, runFollow),
		},
		{
			Name:        proveCommand,
			Description: "ask Loom for a proof job running a script at a commit",
			Flags:       proveFlags,
			Run:         exiting(proveFlags, nil, runProve),
		},
		{
			Name:        auditReadsCommand,
			Description: "each tracked file a traced fill's test read that its unit's key doesn't hold",
			Flags:       auditReadsFlags,
			Positionals: []steward.Positional{tracePositional},
			Run: exiting(auditReadsFlags, []steward.Positional{tracePositional},
				func(arguments []string, environment steward.Environment) int {
					return runAuditReads(arguments, environment, tools)
				}),
		},
		{
			Name:        releasePlanCommand,
			Description: "the version a release of HEAD takes, and whether anything shipped changed",
			Run:         exiting(nil, nil, runReleasePlan),
		},
		{
			Name:        npmServedCommand,
			Description: "wait until npm serves packages at a version",
			Flags:       npmServedFlags,
			Run:         exiting(npmServedFlags, nil, npmServedPackages(runNpmServed)),
		},
	}
}

// givenArguments are the flags and positionals the library parsed for the command, as its own reader reads them: each
// flag given as `--name=value`, or `--name` for a switch, in the order declared, then each positional given.
func givenArguments(
	commandContext *steward.ProjectCommandContext,
	flags []steward.Flag,
	positionals []steward.Positional,
) []string {
	arguments := []string{}
	for _, declared := range flags {
		value, given := commandContext.Flag(declared.Name)
		switch {
		case !given:
		case declared.TakesValue:
			arguments = append(arguments, "--"+declared.Name+"="+value)
		default:
			arguments = append(arguments, "--"+declared.Name)
		}
	}
	for _, declared := range positionals {
		if value, given := commandContext.Positional(declared.Name); given {
			arguments = append(arguments, value)
		}
	}
	return arguments
}

// exiting is a command's Run for a reader that answers its own exit code.
func exiting(
	flags []steward.Flag,
	positionals []steward.Positional,
	run func(arguments []string, environment steward.Environment) int,
) func(*steward.ProjectCommandContext) int {
	return func(commandContext *steward.ProjectCommandContext) int {
		return run(givenArguments(commandContext, flags, positionals), commandContext.Environment)
	}
}

// refusing is a command's Run for a reader that answers an error: none is exit 0, and any is a refusal, said on
// standard error under the command's name, exit refusedExitCode.
func refusing(
	name string,
	flags []steward.Flag,
	positionals []steward.Positional,
	run func(arguments []string, environment steward.Environment) error,
) func(*steward.ProjectCommandContext) int {
	return func(commandContext *steward.ProjectCommandContext) int {
		environment := commandContext.Environment
		if runError := run(givenArguments(commandContext, flags, positionals), environment); runError != nil {
			// Ignored: the exit code already reports the refusal, and standard error is the only place left to say why.
			fmt.Fprintf(environment.StandardError, "steward %s: refused: %v\n", name, runError)
			return refusedExitCode
		}
		return 0
	}
}

// runRenames is the renames command: the moves from the base to the candidate (readRevisions) and every line still
// naming a moved path, read through git in the checkout (writeRenames).
func runRenames(arguments []string, environment steward.Environment) error {
	revisions, revisionsError := readRevisions(renamesCommand, arguments, environment)
	if revisionsError != nil {
		return revisionsError
	}
	git := renames.CommandGit(environment.WorkingDirectory, toolchain.GitEnvironment())
	listing, listError := renames.List(git, revisions.base, revisions.candidate)
	if listError != nil {
		return listError
	}
	return writeRenames(environment.StandardOutput, revisions, listing)
}

// runRecords is the records command: every file the candidate brings to the base that a public push could read as
// data, by its class.
func runRecords(arguments []string, environment steward.Environment) error {
	revisions, revisionsError := readRevisions(recordsCommand, arguments, environment)
	if revisionsError != nil {
		return revisionsError
	}
	listing, listError := records.List(environment.WorkingDirectory, revisions.base, revisions.candidate)
	if listError != nil {
		return listError
	}
	return listing.Write(environment.StandardOutput, records.Classes)
}

// npmServedPackages is npm-served as the release workflow launches it, through run: --packages names the packages
// joined by commas, the library taking no list of positionals, and npm-served reads them as its arguments after its
// flags.
func npmServedPackages(
	run func(arguments []string, environment steward.Environment) int,
) func(arguments []string, environment steward.Environment) int {
	return func(arguments []string, environment steward.Environment) int {
		read := []string{}
		var packages []string
		for _, argument := range arguments {
			if listed, isPackages := strings.CutPrefix(argument, "--packages="); isPackages {
				packages = strings.Split(listed, ",")
				continue
			}
			read = append(read, argument)
		}
		return run(append(read, packages...), environment)
	}
}

// revisions are the base and candidate a listing command compares, each any revision git resolves to a commit.
type revisions struct {
	base      string
	candidate string
}

// readRevisions reads a listing command's --base and --candidate. The base defaults to STEWARD_BASE_COMMIT, the base a
// runner hands every command, and the candidate to the checkout's `HEAD`. With neither --base nor STEWARD_BASE_COMMIT
// there is nothing to compare against, and the command is refused rather than guess one such as `HEAD^`.
func readRevisions(command string, arguments []string, environment steward.Environment) (revisions, error) {
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	base := flags.String("base", "", "the base to compare against, "+steward.VariableBaseCommit+" when not given")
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
		read.base = environment.Variables[steward.VariableBaseCommit]
	}
	if read.base == "" {
		return revisions{}, errors.New(
			"no --base was given and " + steward.VariableBaseCommit +
				" is unset, so there is no base to compare against",
		)
	}
	if read.candidate == "" {
		return revisions{}, errors.New("--candidate is empty, and names no revision")
	}
	return read, nil
}

// writeRenames writes the renames listing: a line naming the base, the candidate and the counts, every hit a line,
// then the hits in dated records, which are not findings, under a line of their own.
func writeRenames(output io.Writer, compared revisions, listing renames.Listing) error {
	var text strings.Builder
	fmt.Fprintf(&text, "renames %s..%s: %d moves, %d hits, %d in dated records\n", compared.base, compared.candidate,
		len(listing.Moves), len(listing.Hits), len(listing.RecordHits))
	for _, hit := range listing.Hits {
		fmt.Fprintln(&text, hit.String())
	}
	if len(listing.RecordHits) > 0 {
		fmt.Fprintln(&text, "in dated records, which keep naming the paths of their day:")
		for _, hit := range listing.RecordHits {
			fmt.Fprintln(&text, "  "+hit.String())
		}
	}
	_, writeError := io.WriteString(output, text.String())
	return writeError
}
