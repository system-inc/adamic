package unit_key

import (
	"path/filepath"
	"slices"
	"testing"
)

// The files beside the packages of a closure hold the go.mod of a nested module of the graph, which sits beside a
// package of the closure (b's directory holds one, b's module's), unless the caller says its modules are keyed by
// entries, which hold what the module files say. A go.mod no module of the graph owns, a fixture's (c's directory
// holds one), stays in either way, since no entry reads it. The root's own go.mod, go.sum and go.work are left out
// either way, and a file that isn't a module file stays in. Mutants: closureDirectoryFiles ignores withoutModuleFiles,
// which leaves b/go.mod in for true; or leaves out every file named go.mod, which drops c/go.mod for true.
func TestAClosureDirectoryFilesLeaveOutAModuleFileBesideAPackageOnlyWhenAsked(test *testing.T) {
	test.Parallel()
	setup := newModulesTestSetup(test, map[string]string{
		"b/go.mod":    "module example.test/m/b\n",
		"b/go.sum":    "",
		"c/go.mod":    "module example.test/fixture\n",
		"go.work.sum": "example.org/other v1.0.0 h1:other=\n",
	})
	keyer := openModulesTestKeyer(test, setup)
	keyer.listing.byName[modulesTestB].Module = &listedModule{
		Path:  modulesTestB,
		Main:  true,
		GoMod: filepath.Join(keyer.tree.Root(), "b", "go.mod"),
	}
	// The root package joins a's closure, so the files at the root, its module files among them, are the closure's
	// neighbours too.
	packageA := keyer.listing.byName[modulesTestA]
	packageA.Deps = append(slices.Clone(packageA.Deps), modulesTestRoot)
	held, closureError := keyer.closureOf(modulesTestA)
	if closureError != nil {
		test.Fatal(closureError)
	}
	for _, row := range []struct {
		name               string
		withoutModuleFiles bool
		wantNested         bool
	}{
		{"asked to keep the module files", false, true},
		{"asked to leave the module files out", true, false},
	} {
		files, filesError := keyer.closureDirectoryFiles(held, row.withoutModuleFiles)
		if filesError != nil {
			test.Fatalf("%s: %v", row.name, filesError)
		}
		if slices.Contains(files, "b/go.mod") != row.wantNested {
			test.Errorf("%s: the files %q hold b/go.mod is %v, want %v",
				row.name, files, !row.wantNested, row.wantNested)
		}
		if !slices.Contains(files, "c/go.mod") {
			test.Errorf("%s: the files %q leave out c/go.mod, which no module of the graph owns", row.name, files)
		}
		if !slices.Contains(files, "notes.txt") {
			test.Errorf("%s: the files %q leave out notes.txt, which no module file is", row.name, files)
		}
		for _, rootFile := range []string{"go.mod", "go.sum", "go.work", "go.work.sum"} {
			if slices.Contains(files, rootFile) {
				test.Errorf("%s: the files %q hold the root's %s, which every key holds another way",
					row.name, files, rootFile)
			}
		}
	}
}
