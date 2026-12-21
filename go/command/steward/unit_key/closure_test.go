package unit_key

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/closure"
	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// The packages of the closure fixture. a imports b, b imports c, c imports a package of a module outside the tree
// (dep, in go's module cache) and d imports nothing of the tree. a and b have tests and c and d have none.
const (
	closureTestA = "example.test/m/a"
	closureTestB = "example.test/m/b"
	closureTestC = "example.test/m/c"
	closureTestD = "example.test/m/d"
)

// closureTestPackages are the packages of the fixture, the ones a key is read for.
var closureTestPackages = []string{closureTestA, closureTestB, closureTestC, closureTestD}

// closureTestFiles is every file of the fixture's checkout, with extra laid over it.
func closureTestFiles(extra map[string]string) map[string]string {
	files := map[string]string{
		"go.mod":              "module example.test/m\n",
		"a/a.go":              "package a\n",
		"a/a_test.go":         "package a\n// a test\n",
		"a/data.txt":          "embedded\n",
		"a/a_ignored.go":      "package a\n// ignored by a constraint\n",
		"a/a_ignored_test.go": "package a\n// a test ignored by a constraint\n",
		"a/ignored.s":         "// an assembly file ignored by a constraint\n",
		"b/b.go":              "package b\n",
		"b/b_test.go":         "package b\n// a test\n",
		"b/b_ignored_test.go": "package b\n// a test ignored by a constraint\n",
		"c/c.go":              "package c\n",
		"d/d.go":              "package d\n",
		"notes.txt":           "no package lists this\n",
	}
	maps.Copy(files, extra)
	return files
}

// newClosureTestRepository is a repository whose checkout holds the fixture's files and extra.
func newClosureTestRepository(test *testing.T, extra map[string]string) gate_fixture.Repository {
	test.Helper()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(closureTestFiles(extra))
	return repository
}

// newClosureTestCache is the directory of go's module cache the fixture's outside module lives in: a package, its
// go.mod and a go.sum beside it, none of them in any repository.
func newClosureTestCache(test *testing.T) string {
	test.Helper()
	cache := resolveTreeTestDirectory(test, test.TempDir())
	writeTreeTestFile(test, cache, "dep/dep.go", "package dep\n")
	writeTreeTestFile(test, cache, "dep/go.mod", "module example.org/dep\n")
	writeTreeTestFile(test, cache, "dep/go.sum", "a sum of the cache\n")
	return cache
}

// closureTestListing is the listing of the fixture as go prints it for `go list -deps -test ./...`, its files at root
// and the outside module's at cache.
func closureTestListing(root string, cache string, workspace string) *listing {
	module := &listedModule{Path: "example.test/m", Main: true, GoMod: filepath.Join(root, "go.mod")}
	outside := &listedModule{Path: "example.org/dep", GoMod: filepath.Join(cache, "dep", "go.mod")}
	return newListingTestHeldAt(workspace,
		&listedPackage{
			ImportPath: "fmt",
			Directory:  filepath.Join(cache, "goroot", "fmt"),
			Standard:   true,
			GoFiles:    []string{"print.go"},
		},
		&listedPackage{
			ImportPath: "example.org/dep",
			Directory:  filepath.Join(cache, "dep"),
			GoFiles:    []string{"dep.go"},
			Imports:    []string{"fmt"},
			Deps:       []string{"fmt"},
			Module:     outside,
		},
		&listedPackage{
			ImportPath: closureTestC,
			Directory:  filepath.Join(root, "c"),
			GoFiles:    []string{"c.go"},
			Imports:    []string{"example.org/dep"},
			Deps:       []string{"example.org/dep", "fmt"},
			Module:     module,
		},
		&listedPackage{
			ImportPath:     closureTestB,
			Directory:      filepath.Join(root, "b"),
			GoFiles:        []string{"b.go"},
			TestGoFiles:    []string{"b_test.go"},
			IgnoredGoFiles: []string{"b_ignored_test.go"},
			Imports:        []string{closureTestC},
			Deps:           []string{closureTestC, "example.org/dep", "fmt"},
			Module:         module,
		},
		&listedPackage{
			ImportPath:     closureTestB + " [" + closureTestB + ".test]",
			ForTest:        closureTestB,
			Directory:      filepath.Join(root, "b"),
			GoFiles:        []string{"b.go", "b_test.go"},
			TestGoFiles:    []string{"b_test.go"},
			IgnoredGoFiles: []string{"b_ignored_test.go"},
			Imports:        []string{closureTestC},
			Module:         module,
		},
		&listedPackage{
			ImportPath: closureTestB + ".test",
			Directory:  filepath.Join(root, "b"),
			GoFiles:    []string{"_testmain.go"},
			Deps:       []string{closureTestB + " [" + closureTestB + ".test]", closureTestC, "example.org/dep", "fmt"},
			Module:     module,
		},
		&listedPackage{
			ImportPath:        closureTestA,
			Directory:         filepath.Join(root, "a"),
			GoFiles:           []string{"a.go"},
			EmbedFiles:        []string{"data.txt"},
			IgnoredGoFiles:    []string{"a_ignored.go", "a_ignored_test.go"},
			IgnoredOtherFiles: []string{"ignored.s"},
			TestGoFiles:       []string{"a_test.go"},
			Imports:           []string{closureTestB},
			Module:            module,
		},
		&listedPackage{
			ImportPath:        closureTestA + " [" + closureTestA + ".test]",
			ForTest:           closureTestA,
			Directory:         filepath.Join(root, "a"),
			GoFiles:           []string{"a.go", "a_test.go"},
			EmbedFiles:        []string{"data.txt"},
			IgnoredGoFiles:    []string{"a_ignored.go", "a_ignored_test.go"},
			IgnoredOtherFiles: []string{"ignored.s"},
			TestGoFiles:       []string{"a_test.go"},
			Imports:           []string{closureTestB},
			Module:            module,
		},
		&listedPackage{
			ImportPath: closureTestA + ".test",
			Directory:  filepath.Join(root, "a"),
			GoFiles:    []string{"_testmain.go"},
			Deps: []string{
				closureTestA + " [" + closureTestA + ".test]",
				closureTestB,
				closureTestC,
				"example.org/dep",
				"fmt",
			},
			Module: module,
		},
		&listedPackage{
			ImportPath: closureTestD,
			Directory:  filepath.Join(root, "d"),
			GoFiles:    []string{"d.go"},
			Imports:    []string{"fmt"},
			Deps:       []string{"fmt"},
			Module:     module,
		},
	)
}

// newListingTestHeldAt is newListingTestHeld with the workspace file go reads.
func newListingTestHeldAt(workspace string, packages ...*listedPackage) *listing {
	held := newListingTestHeld(packages...)
	held.workspace = workspace
	return held
}

// openClosureTestKeyer is a Keyer over the real tree of repository's checkout and the fixture's listing. The checkout
// has a go.work when workspace is true, which the listing names as the workspace file.
func openClosureTestKeyer(test *testing.T, repository gate_fixture.Repository, cache string, workspace bool) *Keyer {
	test.Helper()
	tree, openError := OpenTree(repository.Root, closure.RunCommand)
	if openError != nil {
		test.Fatal(openError)
	}
	workspaceFile := ""
	if workspace {
		workspaceFile = filepath.Join(tree.Root(), "go.work")
	}
	return &Keyer{
		tree:       tree,
		listing:    closureTestListing(tree.Root(), cache, workspaceFile),
		run:        closureTestRunner,
		closures:   map[string]*packageClosure{},
		moduleKeys: map[string]moduleKeying{},
	}
}

// closureTestRunner is the runner of a Keyer a test builds where it keys no modules: it answers no command, so a test
// that reaches go through it fails naming the command.
func closureTestRunner(directory string, name string, arguments ...string) ([]byte, error) {
	return nil, fmt.Errorf("the closure test's runner holds no answer for %q", name+" "+strings.Join(arguments, " "))
}

// closureTestKeys is the closure key of each package of the fixture, read through a Keyer opened on the checkout as it
// stands.
func closureTestKeys(
	test *testing.T,
	repository gate_fixture.Repository,
	cache string,
	workspace bool,
) map[string]string {
	test.Helper()
	keyer := openClosureTestKeyer(test, repository, cache, workspace)
	keys := map[string]string{}
	for _, importPath := range closureTestPackages {
		held, closureError := keyer.closureOf(importPath)
		if closureError != nil {
			test.Fatal(closureError)
		}
		keys[importPath] = held.key
	}
	return keys
}

// closureTestModuleFiles are the module files whole of importPath's closure, each name to its absolute path.
func closureTestModuleFiles(test *testing.T, keyer *Keyer, importPath string) map[string]string {
	test.Helper()
	held, closureError := keyer.closureOf(importPath)
	if closureError != nil {
		test.Fatal(closureError)
	}
	files, filesError := keyer.moduleFilesWhole(held.packages)
	if filesError != nil {
		test.Fatal(filesError)
	}
	return files
}

// closureTestModuleFileNames are the names of the module files whole of a's closure on the checkout as it stands,
// sorted.
func closureTestModuleFileNames(
	test *testing.T,
	repository gate_fixture.Repository,
	cache string,
	workspace bool,
) []string {
	test.Helper()
	keyer := openClosureTestKeyer(test, repository, cache, workspace)
	return slices.Sorted(maps.Keys(closureTestModuleFiles(test, keyer, closureTestA)))
}

// closureTestModuleKeys is the hash of the module files whole of each package of the fixture, over each file's name
// and value as the whole-files way of the modules part holds them, read through a Keyer opened on the checkout as it
// stands.
func closureTestModuleKeys(
	test *testing.T,
	repository gate_fixture.Repository,
	cache string,
	workspace bool,
) map[string]string {
	test.Helper()
	keyer := openClosureTestKeyer(test, repository, cache, workspace)
	keys := map[string]string{}
	for _, importPath := range closureTestPackages {
		files := closureTestModuleFiles(test, keyer, importPath)
		pairs := [][2]string{}
		for _, name := range slices.Sorted(maps.Keys(files)) {
			value, valueError := keyer.tree.Value(files[name])
			if valueError != nil {
				test.Fatal(valueError)
			}
			pairs = append(pairs, [2]string{name, value})
		}
		hash, hashError := pairsHash(pairs)
		if hashError != nil {
			test.Fatal(hashError)
		}
		keys[importPath] = hash
	}
	return keys
}

// closureTestNames are the names of the files in importPath's closure, sorted.
func closureTestNames(test *testing.T, keyer *Keyer, importPath string) []string {
	test.Helper()
	held, closureError := keyer.closureOf(importPath)
	if closureError != nil {
		test.Fatal(closureError)
	}
	return slices.Sorted(maps.Keys(held.files))
}

func TestAClosureNamesEveryFileTheTestBinaryCompiles(test *testing.T) {
	test.Parallel()
	repository := newClosureTestRepository(test, nil)
	keyer := openClosureTestKeyer(test, repository, newClosureTestCache(test), false)
	// a's closure holds its own test file (through its test variant), its ignored files test and other, its embedded
	// file, b's and c's source files and the outside module's, and the test files of b's directory, which the go
	// command reads though a's test binary compiles none of them. Nothing of fmt is in it, and no
	// go.mod, go.sum or go.work file: the modules are held by the modules part of the key, not by the closure.
	scenarios := []struct {
		importPath string
		want       []string
	}{
		{closureTestA, []string{
			"example.org/dep/dep.go",
			"example.test/m/a/a.go",
			"example.test/m/a/a_ignored.go",
			"example.test/m/a/a_ignored_test.go",
			"example.test/m/a/a_test.go",
			"example.test/m/a/data.txt",
			"example.test/m/a/ignored.s",
			"example.test/m/b/b.go",
			"example.test/m/b/b_ignored_test.go",
			"example.test/m/b/b_test.go",
			"example.test/m/c/c.go",
		}},
		{closureTestB, []string{
			"example.org/dep/dep.go",
			"example.test/m/b/b.go",
			"example.test/m/b/b_ignored_test.go",
			"example.test/m/b/b_test.go",
			"example.test/m/c/c.go",
		}},
		{closureTestC, []string{
			"example.org/dep/dep.go",
			"example.test/m/c/c.go",
		}},
		{closureTestD, []string{
			"example.test/m/d/d.go",
		}},
	}
	for _, scenario := range scenarios {
		want := slices.Sorted(slices.Values(scenario.want))
		if got := closureTestNames(test, keyer, scenario.importPath); !slices.Equal(got, want) {
			test.Errorf("closure of %s names %q, want %q", scenario.importPath, got, want)
		}
	}
}

// The module files are no part of a closure: an edit to a go.mod or a go.sum moves no closure key, since the modules
// part of a key holds them.
func TestAClosureKeyMovesOnlyWithTheFilesItHolds(test *testing.T) {
	test.Parallel()
	scenarios := []struct {
		name  string
		file  string
		moves []string
	}{
		{"a source file of the package", "a/a.go", []string{closureTestA}},
		{"a test file of the package", "a/a_test.go", []string{closureTestA}},
		{"a file the package embeds", "a/data.txt", []string{closureTestA}},
		{"a file its build constraints leave out", "a/a_ignored.go", []string{closureTestA}},
		{"a test file its build constraints leave out", "a/a_ignored_test.go", []string{closureTestA}},
		{"a file that isn't Go its build constraints leave out", "a/ignored.s", []string{closureTestA}},
		{"a source file of a dependency", "b/b.go", []string{closureTestA, closureTestB}},
		{"a test file of a dependency", "b/b_test.go", []string{closureTestA, closureTestB}},
		{
			"a test file a dependency's constraints leave out",
			"b/b_ignored_test.go",
			[]string{closureTestA, closureTestB},
		},
		{"a source file of a dependency's dependency", "c/c.go", []string{closureTestA, closureTestB, closureTestC}},
		{"a source file of a package nothing imports", "d/d.go", []string{closureTestD}},
		{"a file no package lists", "notes.txt", nil},
		{"the module's go.mod, which the modules part holds", "go.mod", nil},
		{"the module's go.sum, which the modules part holds", "go.sum", nil},
	}
	for _, scenario := range scenarios {
		test.Run(scenario.name, func(subtest *testing.T) {
			subtest.Parallel()
			repository := newClosureTestRepository(subtest, nil)
			cache := newClosureTestCache(subtest)
			before := closureTestKeys(subtest, repository, cache, false)
			repository.Commit(map[string]string{scenario.file: "edited\n"})
			after := closureTestKeys(subtest, repository, cache, false)
			for _, importPath := range closureTestPackages {
				moved := before[importPath] != after[importPath]
				if want := slices.Contains(scenario.moves, importPath); moved != want {
					subtest.Errorf(
						"after an edit to %s the key of %s moved is %v, want %v",
						scenario.file,
						importPath,
						moved,
						want,
					)
				}
			}
		})
	}
}

// A file renamed to another name with the same bytes has the same value, so a key that held values alone would stand
// for the package before the rename.
func TestAClosureKeyHoldsEachFilesNameAsWellAsItsValue(test *testing.T) {
	test.Parallel()
	repository := newClosureTestRepository(test, map[string]string{"a/a2.go": "package a\n"})
	cache := newClosureTestCache(test)
	keyer := openClosureTestKeyer(test, repository, cache, false)
	before, beforeError := keyer.closureOf(closureTestA)
	if beforeError != nil {
		test.Fatal(beforeError)
	}
	renamed := openClosureTestKeyer(test, repository, cache, false)
	variant := renamed.listing.byName[closureTestA+" ["+closureTestA+".test]"]
	variant.GoFiles = []string{"a2.go", "a_test.go"}
	after, afterError := renamed.closureOf(closureTestA)
	if afterError != nil {
		test.Fatal(afterError)
	}
	first, firstError := keyer.tree.PathValue("a/a.go")
	second, secondError := keyer.tree.PathValue("a/a2.go")
	if firstError != nil || secondError != nil || first != second {
		test.Fatalf("a.go is %q and a2.go %q (%v, %v), want the same value", first, second, firstError, secondError)
	}
	if before.key == after.key {
		test.Errorf(
			"the key is %s with a.go and with a2.go in its place, want it to move with the file's name",
			before.key,
		)
	}
}

func TestAClosureKeyIsTheSameOnEveryCall(test *testing.T) {
	test.Parallel()
	repository := newClosureTestRepository(test, nil)
	keyer := openClosureTestKeyer(test, repository, newClosureTestCache(test), false)
	first, firstError := keyer.closureOf(closureTestA)
	if firstError != nil {
		test.Fatal(firstError)
	}
	second, secondError := keyer.closureOf(closureTestA)
	if secondError != nil {
		test.Fatal(secondError)
	}
	if first != second {
		test.Error("the closure of a package asked twice was read twice, want it read once and kept")
	}
	// Each keyer reads its closures afresh from the same tree, so the key can't hold the order a map yielded its files
	// in.
	for range 25 {
		fresh := &Keyer{
			tree:       keyer.tree,
			listing:    keyer.listing,
			run:        closureTestRunner,
			closures:   map[string]*packageClosure{},
			moduleKeys: map[string]moduleKeying{},
		}
		held, closureError := fresh.closureOf(closureTestA)
		if closureError != nil {
			test.Fatal(closureError)
		}
		if held.key != first.key {
			test.Fatalf("a keyer read the key %s, another read %s from the same tree", held.key, first.key)
		}
	}
}

// A file outside the root is held by its bytes: a source file of a module in go's cache moves the closure key of each
// package that reaches it. That module's go.mod is held by the modules part, so an edit to it moves the module files'
// hash of each such package and no closure key.
func TestAClosureHoldsAFileOutsideTheRootByItsBytes(test *testing.T) {
	test.Parallel()
	repository := newClosureTestRepository(test, nil)
	cache := newClosureTestCache(test)
	before := closureTestKeys(test, repository, cache, false)
	beforeModules := closureTestModuleKeys(test, repository, cache, false)
	writeTreeTestFile(test, cache, "dep/dep.go", "package dep\n// edited\n")
	afterSource := closureTestKeys(test, repository, cache, false)
	afterSourceModules := closureTestModuleKeys(test, repository, cache, false)
	writeTreeTestFile(test, cache, "dep/go.mod", "module example.org/dep\n// edited\n")
	afterModule := closureTestKeys(test, repository, cache, false)
	afterModuleModules := closureTestModuleKeys(test, repository, cache, false)
	scenarios := []struct {
		name              string
		after             map[string]string
		last              map[string]string
		afterModules      map[string]string
		lastModules       map[string]string
		closureMoves      bool
		moduleFilesMoving bool
	}{
		{"a source file of the outside module", afterSource, before, afterSourceModules, beforeModules, true, false},
		{"the outside module's go.mod", afterModule, afterSource, afterModuleModules, afterSourceModules, false, true},
	}
	for _, scenario := range scenarios {
		for _, importPath := range closureTestPackages {
			reaches := importPath != closureTestD
			moved := scenario.last[importPath] != scenario.after[importPath]
			if want := scenario.closureMoves && reaches; moved != want {
				test.Errorf(
					"after an edit to %s the closure key of %s moved is %v, want %v",
					scenario.name,
					importPath,
					moved,
					want,
				)
			}
			movedModules := scenario.lastModules[importPath] != scenario.afterModules[importPath]
			if want := scenario.moduleFilesMoving && reaches; movedModules != want {
				test.Errorf(
					"after an edit to %s the module files' hash of %s moved is %v, want %v",
					scenario.name,
					importPath,
					movedModules,
					want,
				)
			}
		}
	}
}

// The module files whole name a module's go.sum when the tree tracks it and never when it doesn't, and the closure key
// holds none of them.
func TestTheModuleFilesWholeNameTheModulesGoSumWhenTracked(test *testing.T) {
	test.Parallel()
	const goSum = "example.test/m/go.sum"
	cache := newClosureTestCache(test)

	tracked := newClosureTestRepository(test, map[string]string{"go.sum": "a sum\n"})
	if names := closureTestModuleFileNames(test, tracked, cache, false); !slices.Contains(names, goSum) {
		test.Errorf("with a tracked go.sum the module files whole are %q, want them to name %s", names, goSum)
	}
	before := closureTestModuleKeys(test, tracked, cache, false)
	beforeClosures := closureTestKeys(test, tracked, cache, false)
	tracked.Commit(map[string]string{"go.sum": "another sum\n"})
	after := closureTestModuleKeys(test, tracked, cache, false)
	afterClosures := closureTestKeys(test, tracked, cache, false)
	for _, importPath := range closureTestPackages {
		if before[importPath] == after[importPath] {
			test.Errorf("an edit to the tracked go.sum left the module files' hash of %s the same", importPath)
		}
		if beforeClosures[importPath] != afterClosures[importPath] {
			test.Errorf("an edit to the tracked go.sum moved the closure key of %s, which holds no go.sum", importPath)
		}
	}

	// A go.sum on disk the tree doesn't track is one go wrote on this box, which no key holds: not by name and not by
	// what it holds, and the hash is the one of a tree with no go.sum at all.
	untracked := newClosureTestRepository(test, nil)
	bare := closureTestModuleKeys(test, untracked, cache, false)
	writeTreeTestFile(test, untracked.Root, "go.sum", "a sum go wrote here\n")
	if names := closureTestModuleFileNames(test, untracked, cache, false); slices.Contains(names, goSum) {
		test.Errorf("with an untracked go.sum the module files whole are %q, want them to leave out %s", names, goSum)
	}
	writeTreeTestFile(test, untracked.Root, "go.sum", "a sum go wrote there\n")
	for importPath, key := range closureTestModuleKeys(test, untracked, cache, false) {
		if key != bare[importPath] {
			test.Errorf("an untracked go.sum moved the module files' hash of %s from the bare tree's", importPath)
		}
	}
}

// A module go names by a file that isn't a go.mod (a module with none, whose go.mod is a stand-in go wrote) has no
// go.sum beside it that go reads, so none is named among the module files whole even when the tree tracks a file by
// that name there. The package's source file is in the closure and the module's file is not.
func TestTheModuleFilesWholeNameNoGoSumBesideAModFileThatIsNotGoMod(test *testing.T) {
	test.Parallel()
	repository := newClosureTestRepository(test, map[string]string{
		"sub/s.go":   "package sub\n",
		"sub/m.mod":  "module example.org/sub\n",
		"sub/go.sum": "a sum beside a mod file\n",
	})
	keyer := openClosureTestKeyer(test, repository, newClosureTestCache(test), false)
	root := keyer.tree.Root()
	keyer.listing.byName["example.org/sub"] = &listedPackage{
		ImportPath: "example.org/sub",
		Directory:  filepath.Join(root, "sub"),
		GoFiles:    []string{"s.go"},
		Module:     &listedModule{Path: "example.org/sub", GoMod: filepath.Join(root, "sub", "m.mod")},
	}
	testMain := keyer.listing.byName[closureTestA+".test"]
	testMain.Deps = append(slices.Clone(testMain.Deps), "example.org/sub")
	names := slices.Sorted(maps.Keys(closureTestModuleFiles(test, keyer, closureTestA)))
	if !slices.Contains(names, "example.org/sub/go.mod") {
		test.Errorf("the module files whole are %q, want them to name example.org/sub/go.mod", names)
	}
	if slices.Contains(names, "example.org/sub/go.sum") {
		test.Errorf("the module files whole are %q, want no go.sum beside a module file that isn't go.mod", names)
	}
	if closureNames := closureTestNames(test, keyer, closureTestA); !slices.Contains(
		closureNames,
		"example.org/sub/s.go",
	) || slices.Contains(closureNames, "example.org/sub/go.mod") {
		test.Errorf("the closure names %q, want it to name example.org/sub/s.go and no module file", closureNames)
	}
}

// The workspace's go.work and its go.work.sum are named among the module files whole when go names a workspace, the
// sum only when the tree tracks it, and the closure key holds neither.
func TestTheModuleFilesWholeNameTheWorkspacesFilesWhenTracked(test *testing.T) {
	test.Parallel()
	cache := newClosureTestCache(test)

	both := newClosureTestRepository(test, map[string]string{"go.work": "go 1.27\n", "go.work.sum": "a work sum\n"})
	names := closureTestModuleFileNames(test, both, cache, true)
	for _, want := range []string{"go.work", "go.work.sum"} {
		if !slices.Contains(names, want) {
			test.Errorf("with a workspace the module files whole are %q, want them to name %s", names, want)
		}
	}
	for _, edited := range []string{"go.work", "go.work.sum"} {
		before := closureTestModuleKeys(test, both, cache, true)
		beforeClosures := closureTestKeys(test, both, cache, true)
		both.Commit(map[string]string{edited: "edited\n"})
		after := closureTestModuleKeys(test, both, cache, true)
		afterClosures := closureTestKeys(test, both, cache, true)
		for _, importPath := range closureTestPackages {
			if before[importPath] == after[importPath] {
				test.Errorf("an edit to %s left the module files' hash of %s the same", edited, importPath)
			}
			if beforeClosures[importPath] != afterClosures[importPath] {
				test.Errorf("an edit to %s moved the closure key of %s, which holds no module file", edited, importPath)
			}
		}
	}

	// A go.work.sum on disk the tree doesn't track is not named, as a go.sum isn't.
	only := newClosureTestRepository(test, map[string]string{"go.work": "go 1.27\n"})
	writeTreeTestFile(test, only.Root, "go.work.sum", "a work sum go wrote here\n")
	names = closureTestModuleFileNames(test, only, cache, true)
	if !slices.Contains(names, "go.work") || slices.Contains(names, "go.work.sum") {
		test.Errorf("with an untracked go.work.sum the module files are %q, want go.work and no go.work.sum", names)
	}

	// Go names no workspace, so a go.work the tree tracks is not one the build runs under.
	names = closureTestModuleFileNames(test, both, cache, false)
	if slices.Contains(names, "go.work") || slices.Contains(names, "go.work.sum") {
		test.Errorf("with no workspace the module files whole are %q, want no workspace file", names)
	}
}

func TestAClosureOfAFileTheKeyCannotReadIsAnErrorNamingIt(test *testing.T) {
	test.Parallel()
	repository := newClosureTestRepository(test, nil)
	keyer := openClosureTestKeyer(test, repository, newClosureTestCache(test), false)
	variant := keyer.listing.byName[closureTestA+" ["+closureTestA+".test]"]
	variant.GoFiles = append(variant.GoFiles, "missing.go")
	_, closureError := keyer.closureOf(closureTestA)
	if closureError == nil {
		test.Fatal("the closure of a package with a file that isn't there was keyed")
	}
	if want := "closure file example.test/m/a/missing.go of example.test/m/a"; !strings.Contains(
		closureError.Error(),
		want,
	) {
		test.Errorf("error %q, want it to say %q", closureError, want)
	}
	if _, kept := keyer.closures[closureTestA]; kept {
		test.Error("a closure that failed was kept")
	}
}

func TestAClosureOfAPackageWithNoFilesIsAnError(test *testing.T) {
	test.Parallel()
	repository := newClosureTestRepository(test, nil)
	keyer := openClosureTestKeyer(test, repository, newClosureTestCache(test), false)
	keyer.listing.byName["example.test/m/ghost"] = &listedPackage{ImportPath: "example.test/m/ghost"}
	_, closureError := keyer.closureOf("example.test/m/ghost")
	if closureError == nil ||
		!strings.Contains(closureError.Error(), "go list found no files for example.test/m/ghost") {
		test.Errorf("error %v, want it to say go list found no files for the package", closureError)
	}
}

func TestAClosureRefusesWhatTheListingCannotName(test *testing.T) {
	test.Parallel()
	scenarios := []struct {
		name       string
		importPath string
		change     func(keyer *Keyer)
		want       string
	}{
		{
			"a package go didn't list",
			"example.test/m/nope",
			func(keyer *Keyer) { /* the package is absent from go's listing, so nothing changes */ },
			"doesn't list example.test/m/nope",
		},
		{"a dependency go didn't list", closureTestA, func(keyer *Keyer) {
			testMain := keyer.listing.byName[closureTestA+".test"]
			testMain.Deps = append(slices.Clone(testMain.Deps), "example.org/unlisted")
		}, "example.org/unlisted"},
		{"a dependency go couldn't load", closureTestA, func(keyer *Keyer) {
			keyer.listing.byName[closureTestC].Error = &listedError{Error: "c could not load"}
		}, "c could not load"},
	}
	for _, scenario := range scenarios {
		repository := newClosureTestRepository(test, nil)
		keyer := openClosureTestKeyer(test, repository, newClosureTestCache(test), false)
		scenario.change(keyer)
		_, closureError := keyer.closureOf(scenario.importPath)
		if closureError == nil {
			test.Errorf("%s: the closure of %s was keyed", scenario.name, scenario.importPath)
			continue
		}
		if !strings.Contains(closureError.Error(), scenario.want) {
			test.Errorf("%s: error %q, want it to say %q", scenario.name, closureError, scenario.want)
		}
	}
}

func TestACheckoutFilesAreTheClosureFilesInsideTheRootSortedEachOnce(test *testing.T) {
	test.Parallel()
	repository := newClosureTestRepository(test, nil)
	keyer := openClosureTestKeyer(test, repository, newClosureTestCache(test), false)
	// A second package whose directory is a's lists a.go under its own name, so the file is in the closure twice and
	// is a checkout file once.
	keyer.listing.byName["example.test/m/a_copy"] = &listedPackage{
		ImportPath: "example.test/m/a_copy",
		Directory:  filepath.Join(keyer.tree.Root(), "a"),
		GoFiles:    []string{"a.go"},
		Module:     keyer.listing.byName[closureTestA].Module,
	}
	testMain := keyer.listing.byName[closureTestA+".test"]
	testMain.Deps = append(slices.Clone(testMain.Deps), "example.test/m/a_copy")
	got, filesError := keyer.checkoutFiles(closureTestA)
	if filesError != nil {
		test.Fatal(filesError)
	}
	// The outside module's file and fmt's are in the closure and not in the checkout.
	want := []string{
		"a/a.go",
		"a/a_ignored.go",
		"a/a_ignored_test.go",
		"a/a_test.go",
		"a/data.txt",
		"a/ignored.s",
		"b/b.go",
		"b/b_ignored_test.go",
		"b/b_test.go",
		"c/c.go",
	}
	if !slices.Equal(got, want) {
		test.Errorf("checkout files %q, want %q", got, want)
	}
	held, closureError := keyer.closureOf(closureTestA)
	if closureError != nil {
		test.Fatal(closureError)
	}
	if _, named := held.files["example.org/dep/dep.go"]; !named {
		test.Error("the closure no longer holds the outside module's file, so the checkout files left out nothing")
	}
	if _, filesError := keyer.checkoutFiles("example.test/m/nope"); filesError == nil {
		test.Error("the checkout files of a package go didn't list were given")
	}
}
