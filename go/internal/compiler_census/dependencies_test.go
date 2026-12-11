package compiler_census

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"testing"

	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/tracked"
)

// The census on a stand-in repository: a package that imports the compiler, one that launches a process, one whose only
// marker is in a testdata program, one naming cohere's cmd/adamic_path harness, and a clean one. The first three and
// the compiler's own packages depend on Compiler; the last two don't. The census is the same read from a copy with no
// .git, through its manifest, as a Loom runner's source is. Mutants: go/command/adamic unbounded (adamic_path counts);
// testdata skipped (its owner is missed); launching not counted (the launcher is missed); git's listing alone (the copy
// fails).
func TestDependenciesFollowTheMarkers(test *testing.T) {
	test.Parallel()
	files := map[string]string{
		"go.mod":                          "module example.com/standin\n\ngo 1.24\n",
		"imports/imports.go":              "package imports\n\nconst compiler = \"github.com/system-inc/adamic/go/compiler/lower\"\n",
		"launches/launches.go":            "package launches\n\nimport _ \"os/exec\"\n",
		"fixture/fixture.go":              "package fixture\n",
		"fixture/testdata/program/run.go": "package main\n\nconst driver = \"./go/command/adamic\"\n",
		"harness/harness.go":              "package harness\n\nconst command = \"cmd/adamic_path\"\n",
		"clean/clean.go":                  "package clean\n",
	}
	for _, directory := range Compiler {
		files[directory+"/package.go"] = "package " + filepath.Base(directory) + "\n"
	}
	root := standIn(test, files)
	// A runner's source: the tracked files and the manifest build-tree writes, with no .git.
	source := test.TempDir()
	writeFiles(test, source, files)
	if writeError := tracked.Write(root, source); writeError != nil {
		test.Fatal(writeError)
	}
	want := append([]string{"fixture", "imports", "launches"}, Compiler...)
	sort.Strings(want)
	for _, directory := range []string{root, source} {
		dependencies, dependenciesError := Dependencies(
			directory,
			Platform{OperatingSystem: runtime.GOOS, Architecture: runtime.GOARCH},
		)
		if dependenciesError != nil {
			test.Fatal(dependenciesError)
		}
		var got []string
		for consumer, inputs := range dependencies {
			got = append(got, consumer)
			if !slices.Equal(inputs, Compiler) {
				test.Errorf("%s depends on %v, want the whole compiler", consumer, inputs)
			}
		}
		sort.Strings(got)
		if !slices.Equal(got, want) {
			test.Fatalf("consumers in %s: %v, want %v", directory, got, want)
		}
	}
}

// go/command/adamic names the compiler as a whole path, and only another command (an underscore or a hyphen) and a
// possessive are left out, so every launch spelling still names it. Mutant: the hyphen or the possessive dropped, red
// at their rows; the old bound, which took both for the compiler, red at the first two.
func TestCommandAdamicIsTheCompilerOnlyAsAWholePath(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		source string
		names  bool
	}{
		{"// go/command/adamic_gate/parallel_census reads this", false},
		{"// go/command/adamic's walk", false},
		{`const command = "cmd/adamic_path"`, false},
		{`"command/adamicx"`, false},
		{"go build ./command/adamic-old", false},
		{`"./go/command/adamic"`, true},
		{"go/command/adamic", true},
		{"// go run ./go/command/adamic\n", true},
		{`"go run ./go/command/adamic\nx"`, true},
		{`"./go/command/adamic\"`, true},
		{"sh -c 'go run ./go/command/adamic'", true},
		{"go run ./go/command/adamic; echo", true},
		{"go/command/adamic/internal", true},
		{"go run ./go/command/adamic's", false},
		{"go/command/adamic'sx", true},
	} {
		if got := CompilerReference([]byte(row.source)); got != row.names {
			test.Errorf("CompilerReference(%q) = %v, want %v", row.source, got, row.names)
		}
	}
}

// writeFiles writes each of files, by slash path relative to root, making its directories.
func writeFiles(test *testing.T, root string, files map[string]string) {
	test.Helper()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if createDirectoryError := os.MkdirAll(filepath.Dir(path), 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		if writeError := os.WriteFile(path, []byte(content), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
}

// standIn is a stand-in repository holding files, each tracked in one commit, as the census reads a checkout.
func standIn(test *testing.T, files map[string]string) string {
	test.Helper()
	root := test.TempDir()
	writeFiles(test, root, files)
	for _, arguments := range [][]string{{"init", "-q"}, {"add", "."}, {
		"-c",
		"user.name=census",
		"-c",
		"user.email=census@example.com",
		"-c",
		"commit.gpgsign=false",
		"commit",
		"-qm",
		"stand-in",
	}} {
		if output, combinedOutputError := toolchain.GitCommandIn(
			root,
			arguments...,
		).CombinedOutput(); combinedOutputError != nil {
			test.Fatalf("git %v: %v\n%s", arguments, combinedOutputError, output)
		}
	}
	return root
}
