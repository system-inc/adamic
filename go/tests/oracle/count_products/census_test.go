package count_products

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/lean_census"
)

// importPath is this package's, as go names it.
const importPath = lean_census.ModulePath + "/go/tests/oracle/count_products"

// censusExports is the export data of this package and every package it and its tests import, built ahead
// (TestProduct_CountProductsCensusExports), so the census type-checks with real types.
func censusExports(test testing.TB) string {
	test.Helper()
	// The product's key reads the module files go selects versions by, so an edit to one can move it.
	// Reads: go.mod
	// Reads: go.sum
	// Reads: go.work
	// Reads: go.work.sum
	return build_cache.GoExports(test, "./go/tests/oracle/count_products")
}

func TestProduct_CountProductsCensusExports(test *testing.T) {
	test.Parallel()
	censusExports(test)
}

// repositoryRoot is the tree this package sits in, three directories up.
func repositoryRoot(test *testing.T) string {
	test.Helper()
	root, absolutePathError := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return root
}

// dependencies are the packages this package's own files link, its tests apart, itself among them, as go list names
// them: what a count's lean recipe keys (build_cache's leanRecipeOf, the caller's import closure), and what
// TestTheMeasuringImportsNothingThatLowers holds. go list, as go/compiler/native_runtime/compiler_free's guard reads
// it.
func dependencies(test *testing.T) []string {
	test.Helper()
	listed, outputError := toolchain.CommandIn(
		repositoryRoot(test),
		"go",
		"list",
		"-deps",
		"-f",
		"{{.ImportPath}}",
		"./go/tests/oracle/count_products",
	).Output()
	if outputError != nil {
		test.Fatalf("go list -deps ./go/tests/oracle/count_products: %v", outputError)
	}
	found := strings.Fields(string(listed))
	if !slices.Contains(found, importPath) {
		test.Fatalf(
			"go list's dependencies of go/tests/oracle/count_products don't hold it, so they aren't its: %q",
			found,
		)
	}
	return found
}

// recipeSlice are the packages of the tree a count's recipe keys whole: every one this package links (leanRecipeOf
// lists the caller with -deps, every non-test file of each), go/compiler/native, ir and flow among them, which turn C
// into the counted binary. A count may reach them as it likes, since each of their files is in its key; what the census
// holds is this package's own code.
func recipeSlice(test *testing.T) []string {
	test.Helper()
	var slice []string
	for _, dependency := range dependencies(test) {
		if dependency != importPath && strings.HasPrefix(dependency, lean_census.ModulePath+"/") {
			slice = append(slice, dependency)
		}
	}
	return slice
}

// censusOf is the census of this package's code from entries (lean_census): what it reaches past declaredFiles and its
// recipe's slice, the package variables it reads that anything but their initializers write, and what it can't follow.
// This package's tests are read with it only when they build lean, and none does: go/tests/oracle's test binary settles
// every count, linking this package's files alone.
func censusOf(test *testing.T, entries []string) []string {
	test.Helper()
	root := repositoryRoot(test)
	exports, tree, _, importsError := lean_census.Imports(censusExports(test))
	if importsError != nil {
		test.Fatal(importsError)
	}
	census := lean_census.Census{
		Root: root, Directory: filepath.Join(root, "go", "tests", "oracle", "count_products"), ImportPath: importPath,
		Entries:  entries,
		Declared: declaredFiles(),
		Slice:    recipeSlice(test),
		Exports:  exports, Tree: tree, TestsBuildLean: false,
	}
	// Findings walks every folder of the tree for a //go:linkname, so a file added or removed anywhere moves the key.
	// Reads: *.go
	// Reads paths: *
	findings, findingsError := census.Findings()
	if findingsError != nil {
		test.Fatal(findingsError)
	}
	return findings
}

// A count's build, BuildCountMeasurements, a LeanProductOf build of what it's handed, reaches nothing of this package
// but the files its key declares (declaredFiles), and reads no package variable anything but its initializer writes:
// what its key doesn't hold can't change a count. What clang and the counted programs read as they run is its window's.
// It's one of the two tests build_cache's leanCallers names as this package's census, the gate that opens the lean
// recipe, this package's import closure, to a count, with TestTheCountProductsPathReadsOnlyWhatItsKeyHolds, the other.
// Mutants that each fail it: run.go left out of declaredFiles; a package variable the build reads, written by Product.
func TestTheCountBuildReachesOnlyItsDeclaredFiles(test *testing.T) {
	test.Parallel()
	if findings := censusOf(test, []string{"BuildCountMeasurements"}); len(findings) > 0 {
		test.Fatalf("a count's build reaches past what its key holds:\n%s", strings.Join(findings, "\n"))
	}
}

// pathEntries are the ways into a count from another package: go/tests/oracle's rows (Rows), its product (Product),
// its one row measured in process (Measure), and the build its window runs. Every exported function of this package is
// one of them.
var pathEntries = []string{"Rows", "Product", "Measure", "BuildCountMeasurements"}

// A count's path to its build, from every exported function of this package, reads nothing in process its key doesn't
// hold: no package variable anything but its initializer writes, nothing past declaredFiles and its recipe's slice, and
// nothing the census can't follow, so what Product keys (keyingOf, the rows file's bytes among them) is all a count
// stands on. It's the other test build_cache's leanCallers names as this package's census, beside
// TestTheCountBuildReachesOnlyItsDeclaredFiles. Mutants that each fail it: an exported function left out of
// pathEntries; Product reading a package variable another function writes.
func TestTheCountProductsPathReadsOnlyWhatItsKeyHolds(test *testing.T) {
	test.Parallel()
	findings := censusOf(test, pathEntries)
	findings = append(findings, unfollowedEntries(test, repositoryRoot(test), pathEntries)...)
	if len(findings) > 0 {
		test.Fatalf("a count's path to its build reads past what its key holds:\n%s", strings.Join(findings, "\n"))
	}
}

// unfollowedEntries are this package's exported functions entries doesn't name, each a way into a count from another
// package that no census follows, read from its files as the line builds them (linux/amd64).
func unfollowedEntries(test *testing.T, root string, entries []string) []string {
	test.Helper()
	context := build.Default
	context.GOOS, context.GOARCH = "linux", "amd64"
	directory := filepath.Join(root, "go", "tests", "oracle", "count_products")
	listed, importError := context.ImportDir(directory, 0)
	if importError != nil {
		test.Fatal(importError)
	}
	var findings []string
	for _, name := range listed.GoFiles {
		file, parseFileError := parser.ParseFile(
			token.NewFileSet(),
			filepath.Join(directory, name),
			nil,
			parser.SkipObjectResolution,
		)
		if parseFileError != nil {
			test.Fatal(parseFileError)
		}
		for _, declaration := range file.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if ok &&
				function.Recv == nil &&
				function.Name.IsExported() &&
				!slices.Contains(entries, function.Name.Name) {
				findings = append(findings, fmt.Sprintf(
					"go/tests/oracle/count_products %s: exported, a way into a count, and no entry of pathEntries, so no census follows it",
					function.Name.Name,
				))
			}
		}
	}
	return findings
}
