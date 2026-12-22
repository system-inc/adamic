package build_cache

import (
	"fmt"
	"go/ast"
	"go/parser"
	gotoken "go/token"
	"go/types"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/tests/helpers/lean_census"
)

// makeCensus is every use, in a make_*.go file, of something this package defines in a machinery file: each as
// "make file: identifier (defined in file)", sorted, once. Empty when the make files decide a product's bytes with
// nothing but each other, other packages and the standard library.
func makeCensus(directory string) ([]string, error) {
	fileSet := gotoken.NewFileSet()
	entries, readDirectoryError := os.ReadDir(directory)
	if readDirectoryError != nil {
		return nil, readDirectoryError
	}
	var files []*ast.File
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, parseFileError := parser.ParseFile(
			fileSet,
			filepath.Join(directory, name),
			nil,
			parser.SkipObjectResolution,
		)
		if parseFileError != nil {
			return nil, parseFileError
		}
		// The census reads the package this machine builds: a file another platform builds is no file here.
		if !buildsHere(name) {
			continue
		}
		files = append(files, file)
	}
	// Hermetic: a runner has no `GOROOT`, and a source importer reads the standard library from one (chg_7fdbgdq4 on
	// Cloud: "could not import bytes ... ($goroot not set)"). The census needs only which of this package's own objects
	// each use names, which resolves without any import's contents, so every import is an empty package and the errors
	// that leaves (a selector into one) are left unsaid. A file that doesn't parse still fails it.
	info := &types.Info{Uses: map[*ast.Ident]types.Object{}}
	leftUnsaid := func(error) {
		// A selector into an empty import fails to resolve, and says nothing of this package's own uses.
	}
	// Ignored: the first error Check returns is one leftUnsaid already heard, a selector into an empty import, and a
	// package that didn't type-check at all is the nil checked below.
	checked, _ := (&types.Config{Importer: emptyImports{}, Error: leftUnsaid}).Check(
		"github.com/system-inc/adamic/go/compiler/build_cache",
		fileSet,
		files,
		info,
	)
	if checked == nil {
		return nil, fmt.Errorf("the package in %s didn't type-check at all", directory)
	}
	seen := map[string]bool{}
	for identifier, object := range info.Uses {
		if object == nil || object.Pkg() != checked || !object.Pos().IsValid() {
			continue
		}
		user := filepath.Base(fileSet.Position(identifier.Pos()).Filename)
		definer := filepath.Base(fileSet.Position(object.Pos()).Filename)
		if censusIsMakeFile(user) && !censusIsMakeFile(definer) {
			seen[fmt.Sprintf("%s: %s (defined in %s)", user, identifier.Name, definer)] = true
		}
	}
	census := []string{}
	for line := range seen {
		census = append(census, line)
	}
	sort.Strings(census)
	return census, nil
}

// emptyImports answers every import with an empty, complete package named for its path's last element (the one
// before a major version suffix, as math/rand/v2 is rand), so the census type-checks with no `GOROOT` and no module
// cache.
type emptyImports struct{}

func (emptyImports) Import(path string) (*types.Package, error) {
	elements := strings.Split(path, "/")
	name := elements[len(elements)-1]
	if len(elements) > 1 && len(name) > 1 && name[0] == 'v' && strings.Trim(name[1:], "0123456789") == "" {
		name = elements[len(elements)-2]
	}
	imported := types.NewPackage(path, name)
	imported.MarkComplete()
	return imported, nil
}

// censusIsMakeFile is isMakeFile, or the files MAKE_CENSUS_FILES lists (comma-separated) to try a candidate set.
func censusIsMakeFile(name string) bool {
	if explore := os.Getenv("MAKE_CENSUS_FILES"); explore != "" {
		return slices.Contains(strings.Split(explore, ","), name)
	}
	return isMakeFile(name)
}

// buildsHere says whether a file named name builds on this machine's platform by its name alone, as go reads a
// _<goos>.go suffix.
func buildsHere(name string) bool {
	base := strings.TrimSuffix(name, ".go")
	for _, goos := range []string{"linux", "darwin", "windows", "other"} {
		if strings.HasSuffix(base, "_"+goos) {
			return goos == hostOs() || goos == "other" && !slices.Contains([]string{"linux", "darwin"}, hostOs())
		}
	}
	return true
}

func hostOs() string { return runtime.GOOS }

// TestTheMakeFilesUseNothingFromTheMachinery is guard 1 of the build_cache split (#a328f0h, Loom's ruling 45922): the
// files that decide a product's bytes (make_*.go), the only files of this package a product's key reads, use nothing
// defined in the rest of it, the machinery that keys, traces, settles and stores. So a machinery change can't change a
// product's bytes, and leaving it out of every key is sound. Mutant: a make file calling a machinery helper.
func TestTheMakeFilesUseNothingFromTheMachinery(test *testing.T) {
	test.Parallel()
	census, makeCensusError := makeCensus(".")
	if makeCensusError != nil {
		test.Fatal(makeCensusError)
	}
	if len(census) > 0 {
		test.Fatalf("the make files use %d things the machinery defines:\n%s", len(census), strings.Join(census, "\n"))
	}
}

// The census holds with no `GOROOT`, as on a runner, and still sees a make file using a machinery helper beside a
// standard library call it can't see into: a fixture package whose make file calls helper (defined in helper.go) and
// uses bytes.
// Mutants: the census back on a source importer (with no `GOROOT` it stops at the first import and sees nothing, which
// the whole package's census alone passes); the empty imports' errors read as a failure.
// Not parallel: test.Setenv("GOROOT"), which is process-wide.
func TestTheMakeCensusHoldsWithNoGoRootAndStillSeesAMachineryUse(test *testing.T) {
	test.Setenv("GOROOT", "")
	directory := test.TempDir()
	for name, content := range map[string]string{
		"helper.go":  "package build_cache\n\nfunc helper() int { return 1 }\n",
		"make_x.go":  "package build_cache\n\nimport \"bytes\"\n\nfunc made() int { var buffer bytes.Buffer; buffer.WriteString(\"x\"); return helper() + buffer.Len() }\n",
		"make_y.go":  "package build_cache\n\nfunc alsoMade() int { return made() }\n",
		"other_x.go": "package build_cache\n\nfunc unused() {}\n",
	} {
		if writeError := os.WriteFile(filepath.Join(directory, name), []byte(content), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	census, makeCensusError := makeCensus(directory)
	if makeCensusError != nil || !slices.Equal(census, []string{"make_x.go: helper (defined in helper.go)"}) {
		test.Fatalf("census %q, err %v, want make_x.go's use of helper alone", census, makeCensusError)
	}
}

// A binary that links this package, and isn't its test, keys it by its make files and its listing alone (makeFilesOnly,
// #a328f0h): settle.go, reads.go and the rest of the machinery are in no recipe but this package's own tests', where
// every file still is. Mutants, each caught: makeFilesOnly off (settle.go keyed); the make files skipped too
// (make_go.go missing); the listing dropped; the package's own test recipe narrowed.
// Not parallel: go list runs in the repository.
func TestABinaryLinkingBuildcacheKeysItsMakeFilesAlone(test *testing.T) {
	root := repositoryRootForTest(test)
	linking := recipeOf(root, journalEntry{Package: buildcachePackage + "/cmd/find"})
	if linking.reason != "" {
		test.Fatal(linking.reason)
	}
	for _, want := range []readEntry{
		{Kind: "content", Path: "go/compiler/build_cache/make_go.go"},
		{Kind: "content", Path: "go/compiler/build_cache/make_relative.go"},
		{Kind: packageListingKind, Path: "go/compiler/build_cache"},
		{Kind: "content", Path: "go/compiler/build_cache/cmd/find/main.go"},
	} {
		if !slices.Contains(linking.entries, want) {
			test.Errorf("cmd/find's recipe lacks %+v", want)
		}
	}
	for _, machinery := range []string{"settle.go", "reads.go", "store.go", "buildcache.go"} {
		if entry := (readEntry{
			Kind: "content",
			Path: "go/compiler/build_cache/" + machinery,
		}); slices.Contains(linking.entries, entry) {
			test.Errorf("cmd/find's recipe keys the machinery: %s", entry.Path)
		}
	}
	own := recipeOf(root, journalEntry{Package: buildcachePackage + ".test"})
	if own.reason != "" ||
		!slices.Contains(own.entries, readEntry{Kind: "content", Path: "go/compiler/build_cache/settle.go"}) {
		test.Errorf("this package's own tests' recipe doesn't key settle.go (%s)", own.reason)
	}
}

// goProductCensusExports is the export data of this package and every package it and its tests import, built ahead
// (TestProduct_GoProductCensusExports), so goProduct's lean census type-checks with real types and runs no go.
func goProductCensusExports(test testing.TB) string {
	test.Helper()
	return GoExports(test, "./go/compiler/build_cache")
}

func TestProduct_GoProductCensusExports(test *testing.T) {
	test.Parallel()
	goProductCensusExports(test)
}

// A go product's build, go_plan's Plan.Run, which goProduct hands a plan made before the build's window, reaches
// nothing its recipe doesn't key, and every package variable it reads is written by its own initializer alone. go_plan
// holds no init and no package variable, so rail 1(c) and the invariant hold over its whole package, with no exemption
// (lean_census, Node's and Tests' ruling on adcc8fd771, Node's ruling (B) on b20037f75b).
func TestAGoProductsBuildReadsNoStateButItsInitializers(test *testing.T) {
	test.Parallel()
	root := repositoryRootForTest(test)
	exports, tree, _, importsError := lean_census.Imports(goProductCensusExports(test))
	if importsError != nil {
		test.Fatal(importsError)
	}
	census := lean_census.Census{
		Root:           root,
		Directory:      filepath.Join(root, "go", "compiler", "build_cache", "go_plan"),
		ImportPath:     buildcachePackage + "/go_plan",
		Entries:        []string{"Plan.Run"},
		Declared:       []string{"go/compiler/build_cache/go_plan"},
		Slice:          []string{buildcachePackage + "/go_plan"},
		Exports:        exports,
		Tree:           tree,
		TestsBuildLean: true,
	}
	// The census's linkname walk (lean_census's linknames) reads every Go file under the checkout's root.
	// Reads: *.go
	// Reads paths: *
	findings, findingsError := census.Findings()
	if findingsError != nil {
		test.Fatal(findingsError)
	}
	if len(findings) > 0 {
		test.Fatalf("a go product's build reaches past what its key holds:\n%s", strings.Join(findings, "\n"))
	}
}

// IsMachinery is exactly what a binary linking this package leaves out of its key, of this package's own files, plus
// everything under cmd/, which no product links (#kjgmzt8, Node's ruling): a file of the package is machinery when, and
// only when, cmd/find's recipe doesn't key it. So the seed rule Loom asks it of grows with the split's exclusions,
// never a second list. Mutants, each caught: a make file called machinery; settle.go not; cmd/traced not; a file
// outside the package (go.mod, another package's) called machinery.
// Not parallel: go list runs in the repository.
func TestMachineryIsWhatAProductsKeyLeavesOut(test *testing.T) {
	root := repositoryRootForTest(test)
	linking := recipeOf(root, journalEntry{Package: buildcachePackage + "/cmd/find"})
	if linking.reason != "" {
		test.Fatal(linking.reason)
	}
	entries, readDirectoryError := os.ReadDir(filepath.Join(root, "go", "compiler", "build_cache"))
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	machinery := 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		file := "go/compiler/build_cache/" + entry.Name()
		keyed := slices.Contains(linking.entries, readEntry{Kind: "content", Path: file})
		if IsMachinery(file) == keyed {
			test.Errorf("%s: keyed %v, machinery %v", file, keyed, IsMachinery(file))
		}
		if !keyed {
			machinery++
		}
	}
	if machinery == 0 {
		test.Fatal("no file of the package is machinery, so the comparison saw nothing left out")
	}
	walkError := filepath.WalkDir(filepath.Join(
		root,
		"go",
		"compiler",
		"build_cache",
		"cmd",
	), func(file string, entry os.DirEntry, pathError error) error {
		if pathError != nil || entry.IsDir() {
			return pathError
		}
		relative, relativePathError := filepath.Rel(root, file)
		if relativePathError == nil && !IsMachinery(filepath.ToSlash(relative)) {
			test.Errorf("%s isn't machinery", relative)
		}
		return relativePathError
	})
	if walkError != nil {
		test.Fatal(walkError)
	}
	for _, outside := range []string{
		"go.mod",
		"go.sum",
		"go.work",
		"go/compiler/toolchain/toolchain.go",
		"go/compiler/build_cache/make_go.go",
		"internal/build_cachex/settle.go",
		"go/compiler/build_cache/testdata/settle.go",
		"cmd/traced/main.go",
	} {
		if IsMachinery(outside) {
			test.Errorf("%s is called machinery", outside)
		}
	}
}
