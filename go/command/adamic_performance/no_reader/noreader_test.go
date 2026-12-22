package no_reader

import (
	"bytes"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// performanceFile is the file nothing but its own command may name.
const performanceFile = "Performance.jsonc"

// codeExtensions are the files that build or test something, Go and the line's scripts, each declared by its own Reads
// line above the walk. Docs, data and the file itself are left unread.
var codeExtensions = []string{".go", ".sh", ".py", ".mjs", ".cjs", ".js"}

// enforcers are the files outside go/command/adamic_performance that name Performance.jsonc to hold the same rule this
// test holds, each with why it names the file. None reads it: each names it to fail a change that would. The walk skips
// exactly these paths, and fails one that is gone or no longer names the file, so the list can't outlive its reasons.
var enforcers = map[string]string{
	"go/command/steward/plan/plan.go": "the Plan step's package doc lists the reads rules check, which fails a " +
		"Reads comment reaching the root's Performance.jsonc",
	"go/command/steward/plan/reads_rules.go": "the reads rules check fails a Reads comment whose reads line reaches " +
		"the root's Performance.jsonc, and a Performance.jsonc anywhere but the root",
	"go/command/steward/plan/reads_rules_test.go": "the reads rules check's tests plant the comments and the files " +
		"it fails",
}

// No code outside go/command/adamic_performance names Performance.jsonc, so nothing that builds or tests reads it: the
// line writes it after the gate. Only code is read (codeExtensions), so the walk's key never holds the file itself,
// which moves in every landing, nor the tree's data and baselines; .git, node_modules and every submodule .gitmodules
// lists are never entered. The enforcers name the file to forbid reading it, and each must still be there naming it.
// Mutants: a _test.go elsewhere reading Performance.jsonc, named here; an enforcer that no longer names it.
func TestNothingOutsideItsCommandReadsPerformanceJsonc(test *testing.T) {
	test.Parallel()
	// Reads: *.go
	// Reads: *.sh
	// Reads: *.py
	// Reads: *.mjs
	// Reads: *.cjs
	// Reads: *.js
	root := repositoryRoot(test)
	submodules := submodulePaths(test, root)
	read := 0
	var readers []string
	// enforcing is each enforcer the walk found, and whether it names the file.
	enforcing := map[string]bool{}
	// The walk lists every folder, so a file added or removed anywhere moves the key.
	// Reads paths: *
	walkError := filepath.WalkDir(root, func(path string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		relative, relativePathError := filepath.Rel(root, path)
		if relativePathError != nil {
			return relativePathError
		}
		relative = filepath.ToSlash(relative)
		if entry.Name() == ".git" ||
			entry.IsDir() && (entry.Name() == "node_modules" || slices.Contains(submodules, relative)) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() ||
			strings.HasPrefix(relative, "go/command/adamic_performance/") ||
			!slices.Contains(codeExtensions, filepath.Ext(relative)) {
			return nil
		}
		contents, readError := os.ReadFile(path)
		if readError != nil {
			return readError
		}
		read++
		names := bytes.Contains(contents, []byte(performanceFile))
		if _, isEnforcer := enforcers[relative]; isEnforcer {
			enforcing[relative] = names
			return nil
		}
		if names {
			readers = append(readers, relative)
		}
		return nil
	})
	if walkError != nil {
		test.Fatal(walkError)
	}
	// A walk that read nothing would pass on any tree, so it fails here instead.
	if read == 0 {
		test.Fatalf("read no files under %s; the walk looks in the wrong place", root)
	}
	for _, reader := range readers {
		test.Errorf(
			"%s names %s, which the line writes after the gate: nothing that builds or tests may read it, and only go/command/adamic_performance writes it",
			reader,
			performanceFile,
		)
	}
	for _, enforcer := range slices.Sorted(maps.Keys(enforcers)) {
		names, found := enforcing[enforcer]
		switch {
		case !found:
			test.Errorf(
				"%s is listed as naming %s because %s, but it isn't there: take it off enforcers",
				enforcer,
				performanceFile,
				enforcers[enforcer],
			)
		case !names:
			test.Errorf(
				"%s is listed as naming %s because %s, but no longer names it: take it off enforcers",
				enforcer,
				performanceFile,
				enforcers[enforcer],
			)
		}
	}
	test.Logf(
		"read %d code files; skipped .git, node_modules, go/command/adamic_performance and submodules %v; held the "+
			"enforcers %v apart",
		read,
		submodules,
		slices.Sorted(maps.Keys(enforcing)),
	)
}

// repositoryRoot is the directory above the test's that holds Adamic's go.mod.
func repositoryRoot(test *testing.T) string {
	test.Helper()
	directory, workingDirectoryError := os.Getwd()
	if workingDirectoryError != nil {
		test.Fatal(workingDirectoryError)
	}
	for {
		module, readError := os.ReadFile(filepath.Join(directory, "go.mod"))
		if readError == nil && strings.Contains(string(module), "module github.com/system-inc/adamic\n") {
			return directory
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			test.Fatal("found no directory above the test's holding Adamic's go.mod")
		}
		directory = parent
	}
}

// submodulePaths are the paths .gitmodules lists, which are other repositories and never read.
func submodulePaths(test *testing.T, root string) []string {
	test.Helper()
	// Reads: .gitmodules
	modules, readError := os.ReadFile(filepath.Join(root, ".gitmodules"))
	if readError != nil && !os.IsNotExist(readError) {
		test.Fatal(readError)
	}
	var paths []string
	for _, line := range strings.Split(string(modules), "\n") {
		key, value, found := strings.Cut(line, "=")
		if found && strings.TrimSpace(key) == "path" {
			paths = append(paths, strings.TrimSpace(value))
		}
	}
	return paths
}
