package unit_key

import (
	"slices"
	"testing"
)

// The files beside the packages of a closure hold a nested module's go.mod, which sits beside a package of the closure
// (c's directory holds one), unless the caller says its modules are keyed by entries, which hold what the module files
// say. The root's own go.mod, go.sum and go.work are left out either way, and a file that isn't a module file stays in.
// Mutant: closureDirectoryFiles ignores withoutModuleFiles, which leaves c/go.mod in for true.
func TestAClosureDirectoryFilesLeaveOutAModuleFileBesideAPackageOnlyWhenAsked(test *testing.T) {
	test.Parallel()
	setup := newModulesTestSetup(test, map[string]string{
		"c/go.mod":    "module example.test/m/c\n",
		"go.work.sum": "example.org/other v1.0.0 h1:other=\n",
	})
	keyer := openModulesTestKeyer(test, setup)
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
		if slices.Contains(files, "c/go.mod") != row.wantNested {
			test.Errorf("%s: the files %q hold c/go.mod is %v, want %v",
				row.name, files, !row.wantNested, row.wantNested)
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
