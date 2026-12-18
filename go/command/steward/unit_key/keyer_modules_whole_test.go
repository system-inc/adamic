package unit_key

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
)

// Each way go can build with something the tree's module files don't hold keys the unit's modules by the module files
// whole, and says why in ModulesWhole: a `GOFLAGS` of -mod=mod (go may change the requirements), -modfile (a go.mod the
// graph doesn't hold) or -mod=vendor (vendored copies). An edit to go.mod then moves every unit, as before entries.
// Mutant: graphOf no longer asks module_graph.RefusedFlags, so the flags go on being keyed by entries.
func TestAUnitIsKeyedByTheModuleFilesWholeWhenGoFlagsChangeWhatGoBuildsWith(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		flags  string
		reason string
	}{
		{"-mod=mod", "-mod=mod"},
		{"-modfile=x", "-modfile"},
		{"-mod=vendor", "-mod=vendor"},
	} {
		test.Run(row.flags, func(subtest *testing.T) {
			subtest.Parallel()
			setup := newModulesTestSetup(subtest, nil)
			setup.runner = newModulesTestRunner(modulesTestBase, row.flags)
			modulesTestExpectWholeUntilGoModMoves(subtest, setup, row.reason)
		})
	}
}

// A tracked vendor/modules.txt says the tree builds from vendored copies, so its units are keyed by the module files
// whole and the reason names the file. Mutant: graphOf no longer looks for a tracked vendor/modules.txt.
func TestAUnitIsKeyedByTheModuleFilesWholeWhenTheTreeTracksAVendorDirectory(test *testing.T) {
	test.Parallel()
	setup := newModulesTestSetup(test, map[string]string{"vendor/modules.txt": "# example.org/dep v1.0.0\n"})
	modulesTestExpectWholeUntilGoModMoves(test, setup, "vendor/modules.txt")
}

// A vendor/modules.txt on disk that the tree doesn't track still makes go build from vendored copies, so the units are
// keyed by the module files whole and the reason names the file, as build_cache reads the disk. Mutant: graphOf looks
// for a tracked vendor/modules.txt alone.
func TestAUnitIsKeyedByTheModuleFilesWholeWhenAnUntrackedVendorFileIsOnDisk(test *testing.T) {
	test.Parallel()
	setup := newModulesTestSetup(test, nil)
	writeTreeTestFile(test, setup.repository.Root, "vendor/modules.txt", "# example.org/dep v1.0.0\n")
	modulesTestExpectWhole(test, modulesTestKeys(test, setup), "vendor/modules.txt")
}

// A listing whose workspace is a go.work inside the tree other than the root's is one the graph doesn't read, so the
// units are keyed by the module files whole and the reason says the workspace isn't the root go.work. Mutant: graphOf
// takes any workspace inside the tree for the root's.
func TestAUnitIsKeyedByTheModuleFilesWholeWhenTheWorkspaceIsAnotherGoWorkInTheTree(test *testing.T) {
	test.Parallel()
	setup := newModulesTestSetup(test, map[string]string{"sub/go.work": "go 1.27\n\nuse ..\n"})
	setup.options.workspace = "sub/go.work"
	modulesTestExpectWholeUntilGoModMoves(test, setup, "isn't the tree's root go.work")
}

// A listing whose workspace is a go.work outside the tree (a runner's copy of the root's) stands for the tree's graph
// only when go reads it as the same workspace: one whose use list names another directory is keyed by the module files
// whole, and one that says what the root go.work says, its use naming the tree's directory, is keyed by entries, with
// the keys the units have under the root go.work itself. Mutant: graphOf takes a workspace outside the tree for the
// tree's without asking go work edit, or never takes one for it.
func TestAUnitIsKeyedByEntriesOnlyWhenAWorkspaceOutsideTheTreeSaysWhatTheRootGoWorkSays(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name string
		// uses is the directory the outside go.work's use names, from the tree's root and the outside directory.
		uses func(root string, outside string) string
		same bool
	}{
		{"one that uses another directory", func(root string, outside string) string {
			return filepath.Join(outside, "elsewhere")
		}, false},
		{"one that uses the tree's directory", func(root string, outside string) string { return root }, true},
	} {
		test.Run(row.name, func(subtest *testing.T) {
			subtest.Parallel()
			setup := newModulesTestSetup(subtest, nil)
			inside := modulesTestKeys(subtest, setup)
			root := resolveTreeTestDirectory(subtest, setup.repository.Root)
			outside := resolveTreeTestDirectory(subtest, subtest.TempDir())
			workspace := filepath.Join(outside, "go.work")
			writeTreeTestFile(subtest, outside, "go.work", "go 1.27\n")
			setup.options.workspace = workspace
			setup.runner.canned.answers[modulesTestWorkEditCommand+filepath.Join(root, "go.work")] =
				modulesTestWorkEdit(subtest, ".")
			setup.runner.canned.answers[modulesTestWorkEditCommand+workspace] =
				modulesTestWorkEdit(subtest, row.uses(root, outside))
			if !row.same {
				modulesTestExpectWholeUntilGoModMoves(subtest, setup, "outside the tree")
				return
			}
			outsideResults := modulesTestKeys(subtest, setup)
			modulesTestExpectEntries(subtest, outsideResults)
			if moved := modulesTestMoved(inside, outsideResults); len(moved) != 0 {
				subtest.Errorf("the keys of %q moved with the workspace outside the tree, want none", moved)
			}
		})
	}
}

// When go can't say what it selects (go list -m all fails) no entry can hold the selection, so the units are keyed by
// the module files whole and the reason is go's own. Mutant: moduleEntries ignores the error selected gives.
func TestAUnitIsKeyedByTheModuleFilesWholeWhenGoCannotSayWhatItSelects(test *testing.T) {
	test.Parallel()
	setup := newModulesTestSetup(test, nil)
	setup.runner.canned.failures[modulesTestSelectionCommand] = errors.New("go says no")
	modulesTestExpectWholeUntilGoModMoves(test, setup, "go list -m all, which says what go selects")
}

// A go.mod the graph reads that sits in the checkout and isn't tracked is one go reads and the commit doesn't hold, so
// the units are keyed by the module files whole and the reason names the file. The member's go.mod is ignored by git,
// written after the commit, as one go wrote on this box would be. Mutant: Tree.File reads an untracked file (the
// tracked check dropped), so the graph reads it and the units stay keyed by entries.
func TestAUnitIsKeyedByTheModuleFilesWholeWhenAGoModTheGraphReadsIsNotTracked(test *testing.T) {
	test.Parallel()
	setup := newModulesTestSetup(test, map[string]string{
		"go.work":    "go 1.27\n\nuse (\n\t.\n\t./extra\n)\n",
		".gitignore": "extra/go.mod\n",
	})
	writeTreeTestFile(test, setup.repository.Root, "extra/go.mod", "module example.test/extra\n")
	modulesTestExpectWholeUntilGoModMoves(test, setup, "extra/go.mod")
}

// The module files whole hold the workspace's files as well: with the units keyed by files, an edit to go.work or to
// go.work.sum moves every unit's key, since either can change what go builds. Mutant: moduleFilesWhole leaves the
// workspace's go.work and go.work.sum out.
func TestAWholeFileKeyHoldsTheWorkspaceFilesToo(test *testing.T) {
	test.Parallel()
	setup := newModulesTestSetup(test, map[string]string{"go.work.sum": "example.org/other v1.0.0 h1:other=\n"})
	setup.runner = newModulesTestRunner(modulesTestBase, "-mod=mod")
	before := modulesTestKeys(test, setup)
	for _, change := range []map[string]string{
		{"go.work.sum": "example.org/other v1.0.0 h1:another=\n"},
		{"go.work": "go 1.27\n\nuse .\n\n// edited\n"},
	} {
		setup.repository.Commit(change)
		after := modulesTestKeys(test, setup)
		modulesTestExpectWhole(test, after, "-mod=mod")
		if moved := modulesTestMoved(before, after); !slices.Equal(moved, modulesTestUnits) {
			test.Errorf("after an edit to %v the keys of %q moved, want every unit's", change, moved)
		}
		before = after
	}
}
