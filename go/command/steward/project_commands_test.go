package main

import (
	"bytes"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/steward-go/source/steward"
)

// ranCommand is what one project command run said.
type ranCommand struct {
	exitCode         int
	isProjectCommand bool
	standardOutput   string
	standardError    string
}

// runCommand runs the arguments through steward.Run as main does, the project holding Adamic's own commands over
// tools, in root, with the runner's variables given, and the process's tools when given hands none.
func runCommand(root string, variables map[string]string, tools projectCommandTools, arguments ...string) ranCommand {
	return runCommandWith(root, variables, tools, steward.ToolRunner{}, arguments...)
}

// runCommandWith is runCommand with runner the tools a command's programs run through.
func runCommandWith(
	root string,
	variables map[string]string,
	tools projectCommandTools,
	runner steward.ToolRunner,
	arguments ...string,
) ranCommand {
	var standardOutput bytes.Buffer
	var standardError bytes.Buffer
	commands := projectCommands(tools)
	exitCode := steward.Run(steward.Project{Name: "adamic", Commands: commands}, arguments, steward.Environment{
		StandardOutput:   &standardOutput,
		StandardError:    &standardError,
		Variables:        variables,
		WorkingDirectory: root,
		Now:              time.Now,
		Tools:            runner,
	})
	named := func(command steward.ProjectCommand) bool { return command.Name == arguments[0] }
	return ranCommand{
		exitCode:         exitCode,
		isProjectCommand: len(arguments) > 0 && slices.ContainsFunc(commands, named),
		standardOutput:   standardOutput.String(),
		standardError:    standardError.String(),
	}
}

// renames prints every hit with its file and line, and the hits in dated records apart, under a line of their own.
func TestRenamesCommandPrintsEveryHit(test *testing.T) {
	test.Parallel()
	repository, base, candidate := movedChange(test)
	ran := runCommand(
		repository.directory,
		map[string]string{},
		realProjectCommandTools,
		"renames",
		"--base",
		base,
		"--candidate",
		candidate,
	)
	if !ran.isProjectCommand || ran.exitCode != 0 {
		test.Fatalf(
			"renames: project command %t, exit %d, want true and 0\n%s",
			ran.isProjectCommand,
			ran.exitCode,
			ran.standardError,
		)
	}
	want := "renames " + base + ".." + candidate + ": 2 moves, 2 hits, 1 in dated records\n" +
		"README.md:1: names tools, now scripts (Folder)\n" +
		"guide/start.md:2: names tools, now scripts (Folder)\n" +
		"in dated records, which keep naming the paths of their day:\n" +
		"  results/run.log:1: names tools, now scripts (Folder)\n"
	if ran.standardOutput != want {
		test.Errorf("renames printed\n%s\nwant\n%s", ran.standardOutput, want)
	}
}

// With no --base, renames compares against STEWARD_BASE_COMMIT, and with no --candidate it reads the checkout's `HEAD`.
func TestRenamesCommandReadsTheBaseFromStewardBaseAndTheCandidateFromHead(test *testing.T) {
	test.Parallel()
	repository, base, _ := movedChange(test)
	ran := runCommand(
		repository.directory,
		map[string]string{steward.VariableBaseCommit: base},
		realProjectCommandTools,
		"renames",
	)
	if ran.exitCode != 0 {
		test.Fatalf("renames exited %d, want 0\n%s", ran.exitCode, ran.standardError)
	}
	if want := "renames " + base + "..HEAD: 2 moves, 2 hits, 1 in dated records\n"; !strings.HasPrefix(
		ran.standardOutput,
		want,
	) {
		test.Errorf("renames printed\n%s\nwant it to open with\n%s", ran.standardOutput, want)
	}
}

// records prints the record listing: its counts, then each listed file under its class.
func TestRecordsCommandPrintsTheListing(test *testing.T) {
	test.Parallel()
	repository, base, candidate := movedChange(test)
	ran := runCommand(
		repository.directory,
		map[string]string{},
		realProjectCommandTools,
		"records",
		"--base="+base,
		"--candidate="+candidate,
	)
	if !ran.isProjectCommand || ran.exitCode != 0 {
		test.Fatalf(
			"records: project command %t, exit %d, want true and 0\n%s",
			ran.isProjectCommand,
			ran.exitCode,
			ran.standardError,
		)
	}
	for _, want := range []string{
		"records " + base + ".." + candidate + ": 4 listed, 2 the push hook would refuse\n",
		"  tables/new.csv: its bytes are already public at tables/old.csv;",
		"  notes/old.log: a .log file;",
		"the push hook passes it, since the base tracks this path\n",
	} {
		if !strings.Contains(ran.standardOutput, want) {
			test.Errorf("records printed no %q\n%s", want, ran.standardOutput)
		}
	}
}

// A listing command with no base to compare against, or an argument it doesn't take, is refused with the contract's
// code for Refused, naming why.
func TestListingCommandsRefuseWhatTheyCantRead(test *testing.T) {
	test.Parallel()
	repository, base, _ := movedChange(test)
	for _, example := range []struct {
		arguments []string
		says      string
	}{
		{arguments: []string{"renames"}, says: "no --base was given and STEWARD_BASE_COMMIT is unset"},
		{
			arguments: []string{"records", "--candidate", "HEAD"},
			says:      "no --base was given and STEWARD_BASE_COMMIT is unset",
		},
		{
			arguments: []string{"renames", "--base", base, "--everything"},
			says:      "everything",
		},
		{arguments: []string{"records", "--base", base, "HEAD"}, says: "HEAD"},
		{
			arguments: []string{"renames", "--base", strings.Repeat("0", 40)},
			says:      "resolving 0000000000000000000000000000000000000000",
		},
	} {
		ran := runCommand(repository.directory, map[string]string{}, realProjectCommandTools, example.arguments...)
		if !ran.isProjectCommand || ran.exitCode != 2 {
			test.Errorf(
				"%v: project command %t, exit %d, want true and 2",
				example.arguments,
				ran.isProjectCommand,
				ran.exitCode,
			)
		}
		if !strings.Contains(ran.standardError, example.says) {
			test.Errorf("%v: standard error says no %q\n%s", example.arguments, example.says, ran.standardError)
		}
	}
}

// closure prints what closure.Print writes for the project's root, and is refused when that can't be read.
func TestClosureCommandPrintsTheTreesClosure(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	var printedFor []string
	printing := projectCommandTools{printClosure: func(printedRoot string, output io.Writer) error {
		printedFor = append(printedFor, printedRoot)
		_, writeError := io.WriteString(output, "{\"go\": {\"toolchain\": \"go1.27.1\"}}\n")
		return writeError
	}}
	ran := runCommand(root, map[string]string{}, printing, "closure")
	if !ran.isProjectCommand || ran.exitCode != 0 || ran.standardOutput != "{\"go\": {\"toolchain\": \"go1.27.1\"}}\n" {
		test.Errorf(
			"closure: project command %t, exit %d, printed %q",
			ran.isProjectCommand,
			ran.exitCode,
			ran.standardOutput,
		)
	}
	if len(printedFor) != 1 || printedFor[0] != root {
		test.Errorf("closure read the trees %v, want only %s", printedFor, root)
	}
	failing := projectCommandTools{
		printClosure: func(string, io.Writer) error { return errors.New("go.sum can't be read") },
	}
	if ran := runCommand(root, map[string]string{}, failing, "closure"); ran.exitCode != 2 ||
		!strings.Contains(ran.standardError, "go.sum can't be read") {
		test.Errorf(
			"a closure that can't be read exited %d saying %q, want 2 and its reason",
			ran.exitCode,
			ran.standardError,
		)
	}
	if ran := runCommand(root, map[string]string{}, printing, "closure", "--json"); ran.exitCode != 2 {
		test.Errorf("closure with an argument exited %d, want 2", ran.exitCode)
	}
}

// Every other command line is steward.Run's: the library's standard commands, its flags, and none at all.
func TestOtherCommandLinesAreTheLibrarys(test *testing.T) {
	test.Parallel()
	for _, arguments := range [][]string{nil, {"verify"}, {"explain"}, {"generate"}, {"--help"}, {"lay-only"}} {
		ran := runCommand(test.TempDir(), map[string]string{}, realProjectCommandTools, arguments...)
		if ran.isProjectCommand {
			test.Errorf("%v was read as a project command", arguments)
		}
	}
}
