package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/darwin"
	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
	"github.com/system-inc/adamic/go/internal/compiler_census"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// darwinCommandTree is a base whose tree each candidate keeps, read by the darwin commands at the candidate: rules
// giving go/internal/apple and examples/apple to darwin with an exemption among them, a compiler map naming no
// compiler for the leg, and the leg's package.
var darwinCommandTree = map[string]string{
	"go.mod":                "module example.invalid/standin\n\ngo 1.27\n",
	compiler_census.MapPath: `{"version": 1, "packages": {}, "launchers": {}}` + "\n",
	reads_lines.ExecutorsPath: "darwin         go/internal/apple/*\n" +
		"darwin         examples/apple/*\n" +
		"a-check-exempt examples/apple/exempt/*.a\n",
	"go/internal/apple/apple.go":      "package apple\n",
	"examples/apple/window.a":         "const window = 1;\n",
	"examples/apple/exempt/fixture.a": "not a program\n",
}

// darwinCommandTools are the project commands' tools with a go that lists the leg's package alone, never running go.
var darwinCommandTools = projectCommandTools{darwinGoList: func(root string) darwin.GoList {
	return func([]string, map[string]string) (string, int, string, error) {
		return filepath.Join(root, "go", "internal", "apple") + "\n", 0, "", nil
	}
}}

// darwin-paths prints the candidate's darwinPaths, the one the Darwin step matches a record by, read by the
// candidate's rules: the change from --base, or `STEWARD_BASE_COMMIT`, to the checkout's `HEAD` when no --sha is given.
func TestDarwinPathsCommandPrintsTheCandidatesDigest(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	base := repository.Commit(darwinCommandTree)
	candidate := repository.Commit(map[string]string{"go/internal/apple/apple.go": "package apple\n\nconst x = 1\n"})
	want, digestError := darwin.ReadPathsDigest(
		gate.Change{Base: base, Candidate: candidate, Repository: repository.Root},
		repository.Root,
		darwinCommandTools.darwinGoList(repository.Root),
	)
	if digestError != nil {
		test.Fatal(digestError)
	}
	for _, example := range []struct {
		variables map[string]string
		arguments []string
	}{
		{variables: map[string]string{}, arguments: []string{"--base", base}},
		{variables: map[string]string{"STEWARD_BASE_COMMIT": base}, arguments: []string{"--sha", candidate}},
	} {
		ran := runCommand(repository.Root, example.variables, darwinCommandTools,
			append([]string{darwinPathsCommand}, example.arguments...)...)
		if !ran.isProjectCommand || ran.exitCode != 0 || ran.standardOutput != want+"\n" {
			test.Errorf("%v: project command %t, exit %d, printed %q, want true, 0 and %q\n%s", example.arguments,
				ran.isProjectCommand, ran.exitCode, ran.standardOutput, want, ran.standardError)
		}
	}
}

// darwin-a-paths prints each darwin program of the candidate its own rules don't exempt, one a line, reading git
// alone.
func TestDarwinAPathsCommandPrintsEachDarwinProgram(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	base := repository.Commit(darwinCommandTree)
	repository.Commit(map[string]string{"examples/apple/menu.a": "const menu = 1;\n"})
	ran := runCommand(repository.Root, map[string]string{}, projectCommandTools{}, darwinAPathsCommand, "--base", base)
	if want := "examples/apple/menu.a\nexamples/apple/window.a\n"; !ran.isProjectCommand || ran.exitCode != 0 ||
		ran.standardOutput != want {
		test.Errorf("project command %t, exit %d, printed %q, want true, 0 and %q\n%s", ran.isProjectCommand,
			ran.exitCode, ran.standardOutput, want, ran.standardError)
	}
}

// A darwin command with no base, an argument it doesn't take, or a tip the checkout isn't at is refused with the
// contract's code for Refused, naming why, and prints no digest.
func TestDarwinCommandsRefuseWhatTheyCantRead(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	base := repository.Commit(darwinCommandTree)
	candidate := repository.Commit(map[string]string{"go/internal/apple/apple.go": "package apple\n\nconst x = 1\n"})
	repository.Commit(map[string]string{"README.md": "words\n"})
	for _, example := range []struct {
		arguments []string
		says      string
	}{
		{arguments: []string{darwinPathsCommand}, says: "no --base was given and STEWARD_BASE_COMMIT is unset"},
		{arguments: []string{darwinAPathsCommand, "--base", base, "HEAD"}, says: "the argument \"HEAD\""},
		{
			arguments: []string{darwinPathsCommand, "--base", base, "--sha", candidate},
			says:      "no darwinPaths: " + repository.Root + " is checked out at",
		},
	} {
		ran := runCommand(repository.Root, map[string]string{}, darwinCommandTools, example.arguments...)
		if !ran.isProjectCommand || ran.exitCode != 2 || ran.standardOutput != "" ||
			!strings.Contains(ran.standardError, example.says) {
			test.Errorf("%v: project command %t, exit %d, printed %q, want true, 2, nothing and %q\n%s",
				example.arguments, ran.isProjectCommand, ran.exitCode, ran.standardOutput, example.says,
				ran.standardError)
		}
	}
}
