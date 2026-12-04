// Package census holds the census of stage3/lane/adapted_tree's build,
// TestTheAdaptedTreeBuildReachesOnlyItsDeclaredFile, in a package of its own. It builds export data of adapted_tree's
// whole closure, the compiler's included, and its walk reads every Go file of the checkout, so in adapted_tree its
// unit's key held both, and lane, which holds adapted_tree's product key, reran all 51 units on every Go edit and every
// compiler edit. Here no package holds it as a product (#4ps0v4x).
package census

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/lean_census"
)

// buildcacheSlice are the packages of the tree buildcache links, which the build may reach as it likes, and nothing
// else of the tree. A reviewed lean caller's build is keyed by the recipe of the binary that settles it (settle.go's
// recipeFor, since only buildcache's own builds take leanRecipeOf), and buildcache's part of that recipe is counted by
// its make files: a buildcache file outside them, as pinned.go is, moves no key (#yzwm4rj).
var buildcacheSlice = []string{
	lean_census.ModulePath + "/internal/buildcache", lean_census.ModulePath + "/internal/buildcache/goplan",
	lean_census.ModulePath + "/internal/buildcache/location", lean_census.ModulePath + "/internal/child_guard",
	lean_census.ModulePath + "/internal/toolchain",
}

// censusExports is the export data of stage3/lane/adapted_tree and every package it and its tests import, built ahead
// (TestProduct_AdaptedTreeCensusExports), so the build's census type-checks with real types and runs no go.
func censusExports(test testing.TB) string {
	test.Helper()
	return build_cache.GoExports(test, "./stage3/lane/adapted_tree")
}

func TestProduct_AdaptedTreeCensusExports(test *testing.T) {
	test.Parallel()
	censusExports(test)
}

// The adapted tree's build, a LeanProductOf build of what it's handed, reaches nothing but adaptedtree.go, which its
// recipe keys, and buildcache's slice, and reads no package variable written outside its initializer: what its key
// doesn't hold can't change what it builds. The census sees Go alone; what apply.py and node read as it runs is the
// window's, keyed under the trace (buildcache's TestAHandedBuildsUndeclaredReadIsKeyedByItsWindow). It lives here, in
// a package of its own, so adapted_tree's key holds neither the compiler's closures it builds export data for nor every
// Go file its walk reads (#4ps0v4x). Mutant that fails it: a package variable the build reads, written by Product.
func TestTheAdaptedTreeBuildReachesOnlyItsDeclaredFile(test *testing.T) {
	test.Parallel()
	// go test runs the package's tests from stage3/lane/adapted_tree/census, four directories below the checkout.
	root, absolutePathError := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	exports, tree, _, importsError := lean_census.Imports(censusExports(test))
	if importsError != nil {
		test.Fatal(importsError)
	}
	// A slice package that isn't listed is one buildcache no longer links, or renamed: the slice is out of date.
	for _, packagePath := range buildcacheSlice {
		if !slices.Contains(tree, packagePath) {
			test.Fatalf("buildcache's slice names %s, which adapted_tree's listing doesn't hold: %v", packagePath, tree)
		}
	}
	census := lean_census.Census{
		Root:           root,
		Directory:      filepath.Join(root, "stage3", "lane", "adapted_tree"),
		ImportPath:     lean_census.ModulePath + "/stage3/lane/adapted_tree",
		Entries:        []string{"build"},
		Declared:       []string{"stage3/lane/adapted_tree/adaptedtree.go"},
		Slice:          buildcacheSlice,
		Exports:        exports,
		Tree:           tree,
		TestsBuildLean: true,
	}
	findings, findingsError := census.Findings()
	if findingsError != nil {
		test.Fatal(findingsError)
	}
	if len(findings) > 0 {
		test.Fatalf("the adapted tree's build reaches past what its key holds:\n%s", strings.Join(findings, "\n"))
	}
}
