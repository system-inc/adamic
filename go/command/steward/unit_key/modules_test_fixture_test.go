package unit_key

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/closure"
	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
	"github.com/system-inc/adamic/go/command/steward/unit_key/build_floor"
)

// The packages and modules of the modules fixture. The tree's module has a root package and four packages, a to d: a
// imports b, b imports c, c imports dep, a module outside the tree, and d imports nothing. tool is a compiler, which
// imports compilerdep, another outside module. unused is a module the tree requires and no package imports. No
// package has tests, so every unit's closure is its package and what it imports.
const (
	modulesTestRoot               = "example.test/m"
	modulesTestA                  = "example.test/m/a"
	modulesTestB                  = "example.test/m/b"
	modulesTestC                  = "example.test/m/c"
	modulesTestD                  = "example.test/m/d"
	modulesTestCompiler           = "example.test/m/tool"
	modulesTestDependency         = "example.org/dep"
	modulesTestCompilerDependency = "example.org/compilerdep"
	modulesTestUnused             = "example.org/unused"
)

// modulesTestUnits are the fixture's units, sorted.
var modulesTestUnits = []string{modulesTestA, modulesTestB, modulesTestC, modulesTestD}

// modulesTestHex is a key as the package writes one: sha256, 64 lowercase hex.
var modulesTestHex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// modulesTestVersions are the versions of the fixture's three outside modules, as a go.mod requires them, as the
// listing names them and as go selects them.
type modulesTestVersions struct {
	dependency         string
	unused             string
	compilerDependency string
}

// modulesTestBase is every outside module at its first version.
var modulesTestBase = modulesTestVersions{dependency: "v1.0.0", unused: "v1.0.0", compilerDependency: "v1.0.0"}

// modulesTestOptions are what a Keyer of the fixture is opened with: the versions its listing names, the workspace file
// its listing says go read (a path from the tree's root, or an absolute path, none when empty) and its compilers by
// package directory.
type modulesTestOptions struct {
	listed    modulesTestVersions
	workspace string
	compilers map[string][]string
	// extend adds packages to the fixture's listing, given the checkout's root.
	extend func(held *listing, root string)
}

// newModulesTestOptions are the options of a tree whose workspace is its root go.work and that declares no compiler.
func newModulesTestOptions() modulesTestOptions {
	return modulesTestOptions{listed: modulesTestBase, workspace: "go.work"}
}

// A modulesTestSetup is a fixture's repository and the go its keyers ask, which a test changes between two openings.
type modulesTestSetup struct {
	repository gate_fixture.Repository
	cache      string
	runner     *modulesTestRunner
	options    modulesTestOptions
}

// modulesTestModuleFiles are the go.mod and go.sum of the tree's module with every outside module at its version in
// versions: a require line and the two go.sum lines for each.
func modulesTestModuleFiles(versions modulesTestVersions) map[string]string {
	modules := []struct{ path, version string }{
		{modulesTestCompilerDependency, versions.compilerDependency},
		{modulesTestDependency, versions.dependency},
		{modulesTestUnused, versions.unused},
	}
	goMod := "module " + modulesTestRoot + "\n\ngo 1.27\n"
	goSum := ""
	for _, each := range modules {
		goMod += "\nrequire " + each.path + " " + each.version + "\n"
		goSum += each.path + " " + each.version + " h1:" + each.version + "=\n" +
			each.path + " " + each.version + "/go.mod h1:" + each.version + "mod=\n"
	}
	return map[string]string{"go.mod": goMod, "go.sum": goSum}
}

// modulesTestFiles is every file of the fixture's checkout with its outside modules at versions, and extra laid over.
func modulesTestFiles(versions modulesTestVersions, extra map[string]string) map[string]string {
	files := map[string]string{
		"go.work":      "go 1.27\n\nuse .\n",
		"root.go":      "package m\n",
		"notes.txt":    "no package lists this\n",
		"a/a.go":       "package a\n",
		"b/b.go":       "package b\n",
		"c/c.go":       "package c\n",
		"d/d.go":       "package d\n",
		"tool/tool.go": "package tool\n",
	}
	maps.Copy(files, modulesTestModuleFiles(versions))
	maps.Copy(files, extra)
	return files
}

// newModulesTestCache is the directory of go's module cache the fixture's two outside modules live in, each a package
// and its go.mod, none of them in any repository.
func newModulesTestCache(test *testing.T) string {
	test.Helper()
	cache := resolveTreeTestDirectory(test, test.TempDir())
	for _, name := range []string{"dep", "compilerdep"} {
		writeTreeTestFile(test, cache, name+"/"+name+".go", "package "+name+"\n")
		writeTreeTestFile(test, cache, name+"/go.mod", "module example.org/"+name+"\n")
	}
	return cache
}

// newModulesTestSetup is a fixture whose one commit holds its files and extra, with go as it answers for the base
// versions and no flags.
func newModulesTestSetup(test *testing.T, extra map[string]string) modulesTestSetup {
	test.Helper()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(modulesTestFiles(modulesTestBase, extra))
	return modulesTestSetup{
		repository: repository,
		cache:      newModulesTestCache(test),
		runner:     newModulesTestRunner(modulesTestBase, ""),
		options:    newModulesTestOptions(),
	}
}

// modulesTestBump commits the go.mod and go.sum that hold the outside modules at versions on top of setup's repository,
// and is setup with its listing naming them and its go selecting them.
func modulesTestBump(setup modulesTestSetup, versions modulesTestVersions) modulesTestSetup {
	setup.repository.Commit(modulesTestModuleFiles(versions))
	setup.options.listed = versions
	setup.runner = newModulesTestRunner(versions, "")
	return setup
}

// modulesTestListing is the listing of the fixture as go prints it for `go list -deps -test ./...`: its files at root,
// the outside modules' at cache, the outside modules at the versions the fixture's listing names.
func modulesTestListing(root string, cache string, workspace string, versions modulesTestVersions) *listing {
	own := &listedModule{Path: modulesTestRoot, Main: true, GoMod: filepath.Join(root, "go.mod")}
	dependency := &listedModule{
		Path:    modulesTestDependency,
		Version: versions.dependency,
		GoMod:   filepath.Join(cache, "dep", "go.mod"),
	}
	compilerDependency := &listedModule{
		Path:    modulesTestCompilerDependency,
		Version: versions.compilerDependency,
		GoMod:   filepath.Join(cache, "compilerdep", "go.mod"),
	}
	held := newListingTestHeld(
		&listedPackage{
			ImportPath: "fmt",
			Directory:  filepath.Join(cache, "goroot", "fmt"),
			Standard:   true,
			GoFiles:    []string{"print.go"},
		},
		&listedPackage{
			ImportPath: modulesTestDependency,
			Directory:  filepath.Join(cache, "dep"),
			GoFiles:    []string{"dep.go"},
			Imports:    []string{"fmt"},
			Deps:       []string{"fmt"},
			Module:     dependency,
		},
		&listedPackage{
			ImportPath: modulesTestCompilerDependency,
			Directory:  filepath.Join(cache, "compilerdep"),
			GoFiles:    []string{"compilerdep.go"},
			Imports:    []string{"fmt"},
			Deps:       []string{"fmt"},
			Module:     compilerDependency,
		},
		&listedPackage{
			ImportPath: modulesTestCompiler,
			Directory:  filepath.Join(root, "tool"),
			GoFiles:    []string{"tool.go"},
			Imports:    []string{modulesTestCompilerDependency},
			Deps:       []string{modulesTestCompilerDependency, "fmt"},
			Module:     own,
		},
		&listedPackage{
			ImportPath: modulesTestC,
			Directory:  filepath.Join(root, "c"),
			GoFiles:    []string{"c.go"},
			Imports:    []string{modulesTestDependency},
			Deps:       []string{modulesTestDependency, "fmt"},
			Module:     own,
		},
		&listedPackage{
			ImportPath: modulesTestB,
			Directory:  filepath.Join(root, "b"),
			GoFiles:    []string{"b.go"},
			Imports:    []string{modulesTestC},
			Deps:       []string{modulesTestC, modulesTestDependency, "fmt"},
			Module:     own,
		},
		&listedPackage{
			ImportPath: modulesTestA,
			Directory:  filepath.Join(root, "a"),
			GoFiles:    []string{"a.go"},
			Imports:    []string{modulesTestB},
			Deps:       []string{modulesTestB, modulesTestC, modulesTestDependency, "fmt"},
			Module:     own,
		},
		&listedPackage{
			ImportPath: modulesTestD,
			Directory:  filepath.Join(root, "d"),
			GoFiles:    []string{"d.go"},
			Imports:    []string{"fmt"},
			Deps:       []string{"fmt"},
			Module:     own,
		},
		// The module's root package, which no unit's closure holds until a test adds it.
		&listedPackage{
			ImportPath: modulesTestRoot,
			Directory:  root,
			GoFiles:    []string{"root.go"},
			Module:     own,
		},
	)
	held.workspace = workspace
	return held
}

// openModulesTestKeyer is a Keyer over the real tree of setup's checkout as it stands, the fixture's listing, setup's
// go and the compilers its options declare, built as Open builds one.
func openModulesTestKeyer(test *testing.T, setup modulesTestSetup) *Keyer {
	test.Helper()
	tree, treeError := OpenTree(setup.repository.Root, closure.RunCommand)
	if treeError != nil {
		test.Fatal(treeError)
	}
	baseline, baselineError := build_floor.DefaultBaseline()
	if baselineError != nil {
		test.Fatal(baselineError)
	}
	workspace := setup.options.workspace
	if workspace != "" && !filepath.IsAbs(workspace) {
		workspace = filepath.Join(tree.Root(), filepath.FromSlash(workspace))
	}
	held := modulesTestListing(tree.Root(), setup.cache, workspace, setup.options.listed)
	if setup.options.extend != nil {
		setup.options.extend(held, tree.Root())
	}
	return &Keyer{
		tree:      tree,
		listing:   held,
		compilers: setup.options.compilers,
		floor: build_floor.New(
			build_floor.Checkout{Root: tree.Root(), Tracked: tree.Paths(), Value: tree.PathValue},
			baseline,
		),
		run:        setup.runner.run,
		closures:   map[string]*packageClosure{},
		moduleKeys: map[string]moduleKeying{},
	}
}

// modulesTestShared is what the units of one tree share, as a gate that sets each field would give it.
func modulesTestShared() Shared {
	return Shared{
		Floor:      FloorNone,
		Tools:      map[string]string{"go": "go1.27.1"},
		GateInputs: "gate-inputs-1",
		LaunchRuns: []string{"a"},
	}
}

// modulesTestKeysOf is the result of every unit of the fixture, each by its import path, from keyer. A unit the floor
// keys on the whole tree fails the test, since a key that moves for every change says nothing of its modules.
func modulesTestKeysOf(test *testing.T, keyer *Keyer) map[string]Result {
	test.Helper()
	results := map[string]Result{}
	for _, importPath := range modulesTestUnits {
		result, keyError := keyer.Key(modulesTestShared(), Unit{Package: importPath})
		if keyError != nil {
			test.Fatalf("the key of %s: %v", importPath, keyError)
		}
		if len(result.Wide) > 0 {
			test.Fatalf("%s is keyed on the whole tree for %q, which no modules test wants", importPath, result.Wide)
		}
		results[importPath] = result
	}
	return results
}

// modulesTestKeys is the result of every unit of the fixture from a Keyer opened on setup as it stands.
func modulesTestKeys(test *testing.T, setup modulesTestSetup) map[string]Result {
	test.Helper()
	return modulesTestKeysOf(test, openModulesTestKeyer(test, setup))
}

// modulesTestMoved are the units, sorted, whose key in after isn't the key they had in before.
func modulesTestMoved(before map[string]Result, after map[string]Result) []string {
	moved := []string{}
	for importPath, result := range after {
		if before[importPath].Key != result.Key {
			moved = append(moved, importPath)
		}
	}
	slices.Sort(moved)
	return moved
}

// modulesTestKeying is the keying of the modules the closure of importPath reaches, as the keyer holds them.
func modulesTestKeying(test *testing.T, keyer *Keyer, importPath string) moduleKeying {
	test.Helper()
	held, closureError := keyer.closureOf(importPath)
	if closureError != nil {
		test.Fatal(closureError)
	}
	keying, keyingError := keyer.moduleKeyOf(held.packages)
	if keyingError != nil {
		test.Fatal(keyingError)
	}
	return keying
}

// modulesTestExpectEntries fails the test for each unit of results that isn't keyed by entries.
func modulesTestExpectEntries(test *testing.T, results map[string]Result) {
	test.Helper()
	for _, importPath := range modulesTestUnits {
		if reason := results[importPath].ModulesWhole; reason != "" {
			test.Errorf("%s is keyed by the module files whole, for %q, want it keyed by entries", importPath, reason)
		}
	}
}

// modulesTestExpectWhole fails the test for each unit of results whose modules aren't keyed by the module files whole
// for a reason that says reason.
func modulesTestExpectWhole(test *testing.T, results map[string]Result, reason string) {
	test.Helper()
	for _, importPath := range modulesTestUnits {
		if got := results[importPath].ModulesWhole; !strings.Contains(got, reason) {
			test.Errorf("%s: ModulesWhole is %q, want it to say %q", importPath, got, reason)
		}
	}
}

// modulesTestExpectWholeUntilGoModMoves holds the whole-file way for a setup whose modules can't be keyed by entries:
// every unit says reason before and after an edit to the tree's go.mod, and the edit, a bump of a module no package
// imports, moves every unit's key, as the module files whole did before entries.
func modulesTestExpectWholeUntilGoModMoves(test *testing.T, setup modulesTestSetup, reason string) {
	test.Helper()
	before := modulesTestKeys(test, setup)
	modulesTestExpectWhole(test, before, reason)
	bumped := modulesTestBase
	bumped.unused = "v1.1.0"
	setup.repository.Commit(modulesTestModuleFiles(bumped))
	after := modulesTestKeys(test, setup)
	modulesTestExpectWhole(test, after, reason)
	if moved := modulesTestMoved(before, after); !slices.Equal(moved, modulesTestUnits) {
		test.Errorf("after an edit to go.mod the keys of %q moved, want every unit's, %q", moved, modulesTestUnits)
	}
}

// modulesTestWorkEdit is what `go work edit -json` prints for a go.work that uses the one directory diskPath.
func modulesTestWorkEdit(test *testing.T, diskPath string) string {
	test.Helper()
	said, marshalError := json.Marshal(map[string]any{
		"Go":  "1.27",
		"Use": []map[string]string{{"DiskPath": diskPath}},
	})
	if marshalError != nil {
		test.Fatal(marshalError)
	}
	return string(said)
}
