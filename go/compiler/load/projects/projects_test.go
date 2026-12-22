package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// repository is the repository's root, from this package's directory. The projects' include directories are walked
// from it, and the files the generator writes read there.
//
// Reads: tsconfig.json
// Reads: go/compiler/load/projects/node/tsconfig.json
// Reads imports: dedication/*
// Reads imports: go/performance/*
// Reads imports: go/compiler/load/testdata/*
// Reads imports: go/tests/oracle/testdata/*
const repository = "../../../.."

// regenerate ends each finding that the committed files are stale: why they can be through no fault of the head that
// fails, and the rerun that ends it. A head cut before another head added, moved or re-imported a source lands there
// with no edit of its own (Compiler's (c) on #kyq0pyn), until Loom regenerates the projects on the candidate itself.
const regenerate = "possibly by another head that landed after this one was cut. Re-cut on main's tip and run " +
	"`go run ./go/compiler/load/projects` from the repository's root"

// The files the generator writes are exactly what `go run ./go/compiler/load/projects` writes from the lists they hold
// and from Load's corrections: the Node project's sources and the sources expected_diagnostics.json leaves out are
// rendered again into both tsconfigs, and the declaration files written again from Load's corrections, with no source
// loaded. A tsconfig whose exclude, order or layout moved from what its lists render, or a correction changed with no
// rerun of the generator, fails this, naming each line. Whether each list holds the sources Load places there is asked
// source by source, a shard of the sources a test, by TestEachSourceIsWhereLoadPlacesIt_000 and the shards after it,
// and TestTheShardsHoldEachSourceOnce holds the lists to sources. Mutant: clearTimeout's declaration deleted from
// host_axioms.d.ts, and this fails naming it.
func TestTheRootProjectsAreLoadsOwn(test *testing.T) {
	test.Parallel()
	committed, _ := committedPlacement(test)
	if !slices.IsSorted(committed.node) || len(slices.Compact(slices.Clone(committed.node))) != len(committed.node) {
		test.Errorf("%s's sources aren't sorted, each once, as the generator writes them; %s", nodeFile, regenerate)
	}
	files, generateError := generated(repository, committed)
	if generateError != nil {
		test.Fatal(generateError)
	}
	for _, name := range generatedFiles {
		committedFile, readError := os.ReadFile(filepath.Join(repository, name))
		if readError != nil {
			test.Fatal(readError)
		}
		if !bytes.Equal(committedFile, files[name]) {
			test.Errorf(
				"%s is stale: it differs from what the generator writes from the lists the projects hold, or a "+
					"correction of Load's changed since it was generated, %s. Only in the committed file:\n%s\n"+
					"Only in what the generator writes:\n%s",
				name,
				regenerate,
				strings.Join(linesOnlyIn(committedFile, files[name]), "\n"),
				strings.Join(linesOnlyIn(files[name], committedFile), "\n"),
			)
		}
	}
}

// linesOnlyIn is each line of one file that the other doesn't hold, in its order.
func linesOnlyIn(one, other []byte) []string {
	held := map[string]bool{}
	for _, line := range strings.Split(string(other), "\n") {
		held[line] = true
	}
	only := []string{}
	for _, line := range strings.Split(string(one), "\n") {
		if !held[line] {
			only = append(only, line)
		}
	}
	return only
}

// committedProjects is the two tsconfigs as the repository holds them, the Node project's files by path from the
// repository's root.
func committedProjects(test *testing.T) (project, project) {
	test.Helper()
	read := func(name string) project {
		data, readError := os.ReadFile(filepath.Join(repository, name))
		if readError != nil {
			test.Fatal(readError)
		}
		var read project
		if decodeError := json.Unmarshal(data, &read); decodeError != nil {
			test.Fatalf("%s: %v", name, decodeError)
		}
		return read
	}
	root, nodeProject := read(rootFile), read(nodeFile)
	for index, file := range nodeProject.Files {
		if !strings.HasPrefix(file, nodeToRoot) {
			test.Fatalf("%s: %s doesn't start from the root, %s", nodeFile, file, nodeToRoot)
		}
		nodeProject.Files[index] = strings.TrimPrefix(file, nodeToRoot)
	}
	return root, nodeProject
}

// nodeDeclarationFiles are the declaration files the Node project names before its sources, as Load roots them.
var nodeDeclarationFiles = []string{
	preludeNodeFile,
	preludeFile,
	regexpLibraryDeclarationFile,
	hostAxiomDeclarationFile,
}

// Each Adamic source under the include directories belongs to exactly one project, or to none when
// expected_diagnostics.json names it left out, so cohere, which gives a file to the nearest tsconfig that includes it,
// never checks one twice or one it's not meant to: the Node project names it in its files, or the root includes it by
// directory and doesn't exclude it by name, never both, and a named source is in neither. Both projects root the
// shared prelude.d.ts and regexp_library.d.ts, as Load roots the prelude and corrects the library in every program,
// and only the Node project its Node console and host_axioms.d.ts. Mutants: one Node source dropped from the root's
// exclude, or a refused source dropped from it, and this fails naming it.
func TestEachSourceHasOneProject(test *testing.T) {
	test.Parallel()
	// sources walks each of the include directories projects.go names.
	// Reads imports: dedication/*
	// Reads imports: go/compiler/load/testdata/*
	// Reads imports: go/tests/oracle/testdata/*
	// Reads imports: go/performance/*
	all, sourcesError := sources(repository)
	if sourcesError != nil {
		test.Fatal(sourcesError)
	}
	expected, readError := readExpectations(repository)
	if readError != nil {
		test.Fatal(readError)
	}
	leftOut := map[string]bool{}
	for _, row := range expected.Refused {
		leftOut[row.File] = true
	}
	for _, row := range expected.Apple {
		leftOut[row.File] = true
	}
	root, nodeProject := committedProjects(test)
	rootDeclarationFiles := []string{preludeConsoleFile, preludeFile, regexpLibraryDeclarationFile}
	if !slices.Equal(root.Files, rootDeclarationFiles) {
		test.Errorf("%s's files are %v, want %v", rootFile, root.Files, rootDeclarationFiles)
	}
	declared := nodeProject.Files[:min(len(nodeProject.Files), len(nodeDeclarationFiles))]
	if !slices.Equal(declared, nodeDeclarationFiles) {
		test.Errorf("%s's files start with %v, want %v", nodeFile, declared, nodeDeclarationFiles)
	}
	inNode := map[string]bool{}
	for _, file := range nodeProject.Files {
		inNode[file] = true
	}
	excluded := map[string]bool{}
	for _, file := range root.Exclude {
		excluded[file] = true
	}
	isSource := map[string]bool{}
	for _, source := range all {
		isSource[source] = true
		heldByNode, heldByRoot := inNode[source], !excluded[source]
		switch {
		case leftOut[source]:
			if heldByNode || heldByRoot {
				test.Errorf("%s is named left out in %s, and a project holds it", source, expectedFile)
			}
		case heldByNode && heldByRoot:
			test.Errorf("%s is in both projects: %s names it and %s includes it", source, nodeFile, rootFile)
		case !heldByNode && !heldByRoot:
			test.Errorf("%s is in neither project: %s excludes it and %s doesn't name it", source, rootFile, nodeFile)
		}
	}
	for _, file := range nodeProject.Files {
		if !slices.Contains(nodeDeclarationFiles, file) && !isSource[file] {
			test.Errorf("%s names %s, which isn't a source under %s's include directories", nodeFile, file, rootFile)
		}
	}
	nodeSources := len(nodeProject.Files) - len(nodeDeclarationFiles)
	test.Logf(
		"%d sources: %d in %s, %d left out, %d in %s",
		len(all),
		nodeSources,
		nodeFile,
		len(leftOut),
		len(all)-nodeSources-len(leftOut),
		rootFile,
	)
}

// Every row of expected_diagnostics.json names a real file. A refused row names a TS code and a cause, an apple row a
// cause, and the projects leave each of their files out: the root excludes it and the Node project doesn't name it. A
// diagnostic row names the project it says holds the file, a TS code, a count and a cause. Each list is sorted and
// each key in it once: (file, code) for refused rows, the file for apple rows, (project, file, code) for diagnostics,
// so a job's comparison against cohere's output reads one list. The comparison itself needs cohere built from its
// submodule and run over the whole tree, so it's the head's count job, never this test. Mutants: a Node project row's
// file moved to the root's project, or a refused row's file dropped from the root's exclude, and this fails naming it.
func TestTheExpectedDiagnosticsNameTheProjects(test *testing.T) {
	test.Parallel()
	expected, readError := readExpectations(repository)
	if readError != nil {
		test.Fatal(readError)
	}
	root, nodeProject := committedProjects(test)
	code := regexp.MustCompile(`^TS[0-9]+$`)
	exists := func(key string, file string) {
		if _, statError := os.Stat(filepath.Join(repository, filepath.FromSlash(file))); statError != nil {
			test.Errorf("%s: %v", key, statError)
		}
	}
	leftOut := func(key string, file string) {
		if !slices.Contains(root.Exclude, file) || slices.Contains(nodeProject.Files, file) {
			test.Errorf("%s: a project holds the file, which %s names left out", key, expectedFile)
		}
	}
	refusedKeys := []string{}
	for _, row := range expected.Refused {
		key := row.File + " " + row.Code
		refusedKeys = append(refusedKeys, key)
		exists(key, row.File)
		leftOut(key, row.File)
		if !code.MatchString(row.Code) || row.Cause == "" {
			test.Errorf("%s: want a TS code and a cause, got %+v", key, row)
		}
	}
	appleKeys := []string{}
	for _, row := range expected.Apple {
		appleKeys = append(appleKeys, row.File)
		exists(row.File, row.File)
		leftOut(row.File, row.File)
		if row.Cause == "" {
			test.Errorf("%s: want a cause", row.File)
		}
	}
	diagnosticKeys := []string{}
	for _, row := range expected.Diagnostics {
		key := row.Project + " " + row.File + " " + row.Code
		diagnosticKeys = append(diagnosticKeys, key)
		exists(key, row.File)
		if !code.MatchString(row.Code) || row.Count < 1 || row.Cause == "" {
			test.Errorf("%s: want a TS code, a count of at least 1 and a cause, got %+v", key, row)
		}
		inNode := slices.Contains(nodeProject.Files, row.File)
		switch row.Project {
		case nodeFile:
			if !inNode {
				test.Errorf("%s: the file isn't among %s's files", key, nodeFile)
			}
		case rootFile:
			if inNode || slices.Contains(root.Exclude, row.File) {
				test.Errorf("%s: %s doesn't hold the file", key, rootFile)
			}
		default:
			test.Errorf("%s: want the project %s or %s", key, rootFile, nodeFile)
		}
	}
	for name, keys := range map[string][]string{
		"refused": refusedKeys, "apple": appleKeys, "diagnostics": diagnosticKeys,
	} {
		if !slices.IsSorted(keys) || len(slices.Compact(slices.Clone(keys))) != len(keys) {
			test.Errorf("the %s rows aren't sorted by their keys, each once", name)
		}
	}
}
