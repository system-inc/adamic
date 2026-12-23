// Package groups_sentinel holds the guard that only a RegExp match's groups shape names the groups sentinel. It reads
// every Go and C file of the compiler, the oracle and the test helpers, so it's a package of its own, and
// go/compiler/native's key needn't hold them for it.
package groups_sentinel

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// groupsSentinelHomes are the only files that may take adamic_groups_methods' address: adamic.h's and exceptions.c's
// tests of it, and the two writers of a RegExp match's groups shape, a literal's and a run-time pattern's. Any other
// shape naming it would throw Node's groups TypeError for an object that isn't one.
var groupsSentinelHomes = []string{
	"go/compiler/native_runtime/c/adamic.h",
	"go/compiler/native_runtime/c/exceptions.c",
	"go/compiler/native_runtime/c/regexp_compile_runtime.c",
	"go/internal/regexp/program.go",
}

// adamic.h says a groups object's sentinel is written into a groups shape and no other; this holds every C file under
// go/compiler, go/internal, go/tests/helpers and go/tests/oracle, the runtime's, and every Go file that isn't a
// test, to that.
func TestGroupsSentinelNamesOnlyGroupsShapes(test *testing.T) {
	test.Parallel()
	// Reads: go/compiler/*.go
	// Reads: go/compiler/*.c
	// Reads: go/compiler/*.h
	// Reads: go/internal/*.go
	// Reads: go/internal/*.c
	// Reads: go/internal/*.h
	// Reads: go/tests/helpers/*.go
	// Reads paths: go/tests/helpers/*
	// Reads: go/tests/oracle/*.go
	// Reads paths: go/tests/oracle/*
	root := filepath.Join("..", "..", "..")
	var found []string
	for _, top := range []string{"go/compiler", "go/internal", "go/tests/helpers", "go/tests/oracle"} {
		walkError := filepath.WalkDir(filepath.Join(
			root,
			top,
		), func(path string, entry fs.DirEntry, pathError error) error {
			if pathError != nil {
				return pathError
			}
			if entry.IsDir() {
				if entry.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(path, "_test.go") ||
				!(strings.HasSuffix(path, ".go") || strings.HasSuffix(path, ".c") || strings.HasSuffix(path, ".h")) {
				return nil
			}
			source, readError := os.ReadFile(path)
			if readError != nil {
				return readError
			}
			if strings.Contains(string(source), "&adamic_groups_methods") {
				relative, relativePathError := filepath.Rel(root, path)
				if relativePathError != nil {
					return relativePathError
				}
				found = append(found, filepath.ToSlash(relative))
			}
			return nil
		})
		if walkError != nil {
			test.Fatal(walkError)
		}
	}
	slices.Sort(found)
	if !slices.Equal(found, groupsSentinelHomes) {
		test.Fatalf("&adamic_groups_methods is taken in %q, want exactly %q", found, groupsSentinelHomes)
	}
}
