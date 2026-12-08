package main

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/steward"
)

// ranVerb is what one project verb run said.
type ranVerb struct {
	exitCode       int
	isProjectVerb  bool
	standardOutput string
	standardError  string
}

// runVerb runs the arguments as main does before steward.Run, in root, with the runner's variables given.
func runVerb(root string, variables map[string]string, tools projectVerbTools, arguments ...string) ranVerb {
	var standardOutput bytes.Buffer
	var standardError bytes.Buffer
	exitCode, isProjectVerb := runProjectVerb(arguments, steward.Environment{
		StandardOutput:   &standardOutput,
		StandardError:    &standardError,
		Variables:        variables,
		WorkingDirectory: root,
	}, tools)
	return ranVerb{
		exitCode:       exitCode,
		isProjectVerb:  isProjectVerb,
		standardOutput: standardOutput.String(),
		standardError:  standardError.String(),
	}
}

// renames prints every hit with its file and line, and the hits in dated records apart, under a line of their own.
func TestRenamesVerbPrintsEveryHit(test *testing.T) {
	test.Parallel()
	repository, base, candidate := movedChange(test)
	ran := runVerb(
		repository.directory,
		map[string]string{},
		realProjectVerbTools,
		"renames",
		"--base",
		base,
		"--candidate",
		candidate,
	)
	if !ran.isProjectVerb || ran.exitCode != 0 {
		test.Fatalf(
			"renames: project verb %t, exit %d, want true and 0\n%s",
			ran.isProjectVerb,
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

// With no --base, renames compares against STEWARD_BASE, and with no --candidate it reads the checkout's `HEAD`.
func TestRenamesVerbReadsTheBaseFromStewardBaseAndTheCandidateFromHead(test *testing.T) {
	test.Parallel()
	repository, base, _ := movedChange(test)
	ran := runVerb(repository.directory, map[string]string{steward.VariableBase: base}, realProjectVerbTools, "renames")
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
func TestRecordsVerbPrintsTheListing(test *testing.T) {
	test.Parallel()
	repository, base, candidate := movedChange(test)
	ran := runVerb(
		repository.directory,
		map[string]string{},
		realProjectVerbTools,
		"records",
		"--base="+base,
		"--candidate="+candidate,
	)
	if !ran.isProjectVerb || ran.exitCode != 0 {
		test.Fatalf(
			"records: project verb %t, exit %d, want true and 0\n%s",
			ran.isProjectVerb,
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

// A listing verb with no base to compare against, or an argument it doesn't take, is refused with the contract's
// code for Refused, naming why.
func TestListingVerbsRefuseWhatTheyCantRead(test *testing.T) {
	test.Parallel()
	repository, base, _ := movedChange(test)
	for _, example := range []struct {
		arguments []string
		says      string
	}{
		{arguments: []string{"renames"}, says: "no --base was given and STEWARD_BASE is unset"},
		{arguments: []string{"records", "--candidate", "HEAD"}, says: "no --base was given and STEWARD_BASE is unset"},
		{
			arguments: []string{"renames", "--base", base, "--everything"},
			says:      "flag provided but not defined: -everything",
		},
		{arguments: []string{"records", "--base", base, "HEAD"}, says: "and was also given HEAD"},
		{
			arguments: []string{"renames", "--base", strings.Repeat("0", 40)},
			says:      "resolving 0000000000000000000000000000000000000000",
		},
	} {
		ran := runVerb(repository.directory, map[string]string{}, realProjectVerbTools, example.arguments...)
		if !ran.isProjectVerb || ran.exitCode != 2 {
			test.Errorf(
				"%v: project verb %t, exit %d, want true and 2",
				example.arguments,
				ran.isProjectVerb,
				ran.exitCode,
			)
		}
		if !strings.Contains(ran.standardError, example.says) {
			test.Errorf("%v: standard error says no %q\n%s", example.arguments, example.says, ran.standardError)
		}
	}
}

// closure prints what closure.Print writes for the project's root, and is refused when that can't be read.
func TestClosureVerbPrintsTheTreesClosure(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	var printedFor []string
	printing := projectVerbTools{printClosure: func(printedRoot string, output io.Writer) error {
		printedFor = append(printedFor, printedRoot)
		_, writeError := io.WriteString(output, "{\"go\": {\"toolchain\": \"go1.27.1\"}}\n")
		return writeError
	}}
	ran := runVerb(root, map[string]string{}, printing, "closure")
	if !ran.isProjectVerb || ran.exitCode != 0 || ran.standardOutput != "{\"go\": {\"toolchain\": \"go1.27.1\"}}\n" {
		test.Errorf(
			"closure: project verb %t, exit %d, printed %q",
			ran.isProjectVerb,
			ran.exitCode,
			ran.standardOutput,
		)
	}
	if len(printedFor) != 1 || printedFor[0] != root {
		test.Errorf("closure read the trees %v, want only %s", printedFor, root)
	}
	failing := projectVerbTools{
		printClosure: func(string, io.Writer) error { return errors.New("go.sum can't be read") },
	}
	if ran := runVerb(root, map[string]string{}, failing, "closure"); ran.exitCode != 2 ||
		!strings.Contains(ran.standardError, "go.sum can't be read") {
		test.Errorf(
			"a closure that can't be read exited %d saying %q, want 2 and its reason",
			ran.exitCode,
			ran.standardError,
		)
	}
	if ran := runVerb(root, map[string]string{}, printing, "closure", "--json"); ran.exitCode != 2 {
		test.Errorf("closure with an argument exited %d, want 2", ran.exitCode)
	}
}

// Every other command line is steward.Run's: the library's standard commands, its flags, and none at all.
func TestOtherCommandLinesAreTheLibrarys(test *testing.T) {
	test.Parallel()
	for _, arguments := range [][]string{nil, {"verify"}, {"explain"}, {"generate"}, {"--help"}, {"lay-only"}} {
		if ran := runVerb(test.TempDir(), map[string]string{}, realProjectVerbTools, arguments...); ran.isProjectVerb {
			test.Errorf("%v was read as a project verb", arguments)
		}
	}
}
