package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/command/steward/darwin"
	"github.com/system-inc/adamic/command/steward/gate"
	"github.com/system-inc/adamic/command/steward/gate/gate_fixture"
	"github.com/system-inc/adamic/internal/compiler_census"
	"github.com/system-inc/adamic/internal/reads_lines"
)

// darwinVerbTree is a base the darwin verbs read: rules giving internal/apple and examples/apple to darwin with an
// exemption among them, a compiler map naming no compiler for the leg, and the leg's package.
var darwinVerbTree = map[string]string{
	"go.mod":                "module example.invalid/standin\n\ngo 1.27\n",
	compiler_census.MapPath: `{"version": 1, "packages": {}, "launchers": {}}` + "\n",
	reads_lines.ExecutorsPath: "darwin         internal/apple/*\n" +
		"darwin         examples/apple/*\n" +
		"a-check-exempt examples/apple/exempt/*.a\n",
	"internal/apple/apple.go":         "package apple\n",
	"examples/apple/window.a":         "const window = 1;\n",
	"examples/apple/exempt/fixture.a": "not a program\n",
}

// darwinVerbTools are the project verbs' tools with a go that lists the leg's package alone, never running go.
var darwinVerbTools = projectVerbTools{darwinGoList: func(root string) darwin.GoList {
	return func([]string, map[string]string) (string, int, string, error) {
		return filepath.Join(root, "internal", "apple") + "\n", 0, "", nil
	}
}}

// darwin-paths prints the candidate's darwinPaths, the one the Darwin step matches a record by, read by the base's
// rules: --base, or `STEWARD_BASE`, and the checkout's `HEAD` when no --sha is given.
func TestDarwinPathsVerbPrintsTheCandidatesDigest(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	base := repository.Commit(darwinVerbTree)
	candidate := repository.Commit(map[string]string{"internal/apple/apple.go": "package apple\n\nconst x = 1\n"})
	want, digestError := darwin.ReadPathsDigest(
		gate.Change{Base: base, Candidate: candidate, Repository: repository.Root},
		repository.Root,
		darwinVerbTools.darwinGoList(repository.Root),
	)
	if digestError != nil {
		test.Fatal(digestError)
	}
	for _, example := range []struct {
		variables map[string]string
		arguments []string
	}{
		{variables: map[string]string{}, arguments: []string{"--base", base}},
		{variables: map[string]string{"STEWARD_BASE": base}, arguments: []string{"--sha", candidate}},
	} {
		ran := runVerb(repository.Root, example.variables, darwinVerbTools,
			append([]string{darwinPathsVerb}, example.arguments...)...)
		if !ran.isProjectVerb || ran.exitCode != 0 || ran.standardOutput != want+"\n" {
			test.Errorf("%v: project verb %t, exit %d, printed %q, want true, 0 and %q\n%s", example.arguments,
				ran.isProjectVerb, ran.exitCode, ran.standardOutput, want, ran.standardError)
		}
	}
}

// darwin-a-paths prints each darwin program of the candidate the base's rules don't exempt, one a line, reading git
// alone.
func TestDarwinAPathsVerbPrintsEachDarwinProgram(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	base := repository.Commit(darwinVerbTree)
	repository.Commit(map[string]string{"examples/apple/menu.a": "const menu = 1;\n"})
	ran := runVerb(repository.Root, map[string]string{}, projectVerbTools{}, darwinAPathsVerb, "--base", base)
	if want := "examples/apple/menu.a\nexamples/apple/window.a\n"; !ran.isProjectVerb || ran.exitCode != 0 ||
		ran.standardOutput != want {
		test.Errorf("project verb %t, exit %d, printed %q, want true, 0 and %q\n%s", ran.isProjectVerb, ran.exitCode,
			ran.standardOutput, want, ran.standardError)
	}
}

// A darwin verb with no base, an argument it doesn't take, or a tip the checkout isn't at is refused with the
// contract's code for Refused, naming why, and prints no digest.
func TestDarwinVerbsRefuseWhatTheyCantRead(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	base := repository.Commit(darwinVerbTree)
	candidate := repository.Commit(map[string]string{"internal/apple/apple.go": "package apple\n\nconst x = 1\n"})
	repository.Commit(map[string]string{"README.md": "words\n"})
	for _, example := range []struct {
		arguments []string
		says      string
	}{
		{arguments: []string{darwinPathsVerb}, says: "no --base was given and STEWARD_BASE is unset"},
		{arguments: []string{darwinAPathsVerb, "--base", base, "HEAD"}, says: "and was also given HEAD"},
		{
			arguments: []string{darwinPathsVerb, "--base", base, "--sha", candidate},
			says:      "no darwinPaths: " + repository.Root + " is checked out at",
		},
	} {
		ran := runVerb(repository.Root, map[string]string{}, darwinVerbTools, example.arguments...)
		if !ran.isProjectVerb || ran.exitCode != 2 || ran.standardOutput != "" ||
			!strings.Contains(ran.standardError, example.says) {
			test.Errorf("%v: project verb %t, exit %d, printed %q, want true, 2, nothing and %q\n%s",
				example.arguments, ran.isProjectVerb, ran.exitCode, ran.standardOutput, example.says,
				ran.standardError)
		}
	}
}
