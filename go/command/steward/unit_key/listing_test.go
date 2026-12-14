package unit_key

import (
	"errors"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The commands readListing runs, as a canned runner is keyed by them.
var (
	listingListCommand      = "go list -buildvcs=false -deps -test " + listedFields + " ./..."
	listingModuleCommand    = "go list -buildvcs=false -m"
	listingWorkspaceCommand = "go env GOWORK"
)

// listingTestRoot is the directory a canned listing is read in. The runner is canned, so it is never read from disk.
const listingTestRoot = "/work/tree"

// listingTestOutput is `go list -json=... -deps -test ./...` for a module of one package with tests: the stream of
// objects go prints, one after another, each as go indents it.
const listingTestOutput = `{
	"ImportPath": "example.test/m/a",
	"Dir": "/work/tree/a",
	"Name": "a",
	"GoFiles": ["a.go"],
	"Imports": ["fmt"],
	"Deps": ["fmt"],
	"Module": {"Path": "example.test/m", "Main": true, "GoMod": "/work/tree/go.mod"}
}
{
	"ImportPath": "example.test/m/a.test",
	"Dir": "/work/tree/a",
	"Name": "main",
	"GoFiles": ["_testmain.go"],
	"Deps": ["example.test/m/a [example.test/m/a.test]", "fmt"]
}
{
	"ImportPath": "example.test/m/a [example.test/m/a.test]",
	"Dir": "/work/tree/a",
	"ForTest": "example.test/m/a",
	"GoFiles": ["a.go", "a_test.go"],
	"TestGoFiles": ["a_test.go"],
	"Error": {"Err": "a could not load"}
}
{
	"ImportPath": "fmt",
	"Dir": "/usr/local/go/src/fmt",
	"Standard": true,
	"GoFiles": ["print.go"],
	"DepsErrors": [{"Err": "a deps error"}]
}
`

// newListingTestCannedRunner is a runner whose three commands answer as given.
func newListingTestCannedRunner(listOutput string, moduleOutput string, workspaceOutput string) *cannedRunner {
	return &cannedRunner{
		answers: map[string]string{
			listingListCommand:      listOutput,
			listingModuleCommand:    moduleOutput,
			listingWorkspaceCommand: workspaceOutput,
		},
		failures: map[string]error{},
	}
}

// newListingTestHeld is a listing that holds packages as go printed them, by name.
func newListingTestHeld(packages ...*listedPackage) *listing {
	held := &listing{module: "example.test/m", byName: map[string]*listedPackage{}}
	for _, listed := range packages {
		held.byName[listed.ImportPath] = listed
		held.ordered = append(held.ordered, listed)
	}
	return held
}

// listingTestImportPaths are the import paths of packages, in order.
func listingTestImportPaths(packages []*listedPackage) []string {
	paths := make([]string, 0, len(packages))
	for _, listed := range packages {
		paths = append(paths, listed.ImportPath)
	}
	return paths
}

func TestAnOwnerIsAnImportPathWithoutGosBracketedSuffix(test *testing.T) {
	test.Parallel()
	scenarios := []struct {
		importPath string
		want       string
	}{
		{"example.test/m/a", "example.test/m/a"},
		{"example.test/m/a [example.test/m/a.test]", "example.test/m/a"},
		{"example.test/m/a_test [example.test/m/a.test]", "example.test/m/a_test"},
		{"example.test/m/a.test", "example.test/m/a.test"},
		{"fmt", "fmt"},
		{"", ""},
	}
	for _, scenario := range scenarios {
		if got := owner(scenario.importPath); got != scenario.want {
			test.Errorf("owner(%q) = %q, want %q", scenario.importPath, got, scenario.want)
		}
	}
}

func TestAnIgnoredTestFileCountsForThePackagesOwnTestVariantsAndNotForADependencys(test *testing.T) {
	test.Parallel()
	ignored := func(importPath string, forTest string) *listedPackage {
		return &listedPackage{
			ImportPath:        importPath,
			ForTest:           forTest,
			IgnoredGoFiles:    []string{"x.go", "x_test.go"},
			IgnoredOtherFiles: []string{"y.s"},
		}
	}
	scenarios := []struct {
		name   string
		listed *listedPackage
		want   []string
	}{
		{"a package", ignored("p/q", ""), []string{"y.s", "x.go"}},
		{"the package's test variant", ignored("p/q [p/q.test]", "p/q"), []string{"y.s", "x.go", "x_test.go"}},
		{
			"the package's external test variant",
			ignored("p/q_test [p/q.test]", "p/q"),
			[]string{"y.s", "x.go", "x_test.go"},
		},
		{"a dependency built for the package's test", ignored("p/r [p/q.test]", "p/q"), []string{"y.s", "x.go"}},
		{
			"a dependency whose name begins with the external test's",
			ignored("p/q_testing [p/q.test]", "p/q"),
			[]string{"y.s", "x.go"},
		},
		{"a package with nothing ignored", &listedPackage{ImportPath: "p/q [p/q.test]", ForTest: "p/q"}, nil},
	}
	for _, scenario := range scenarios {
		if got := ignoredFiles(scenario.listed); !slices.Equal(got, scenario.want) {
			test.Errorf("ignored files of %s %q, want %q", scenario.name, got, scenario.want)
		}
	}
}

func TestAPackagesFilesAreNamedByItsImportPathAndHeldByTheirPaths(test *testing.T) {
	test.Parallel()
	every := func(importPath string, forTest string) *listedPackage {
		return &listedPackage{
			ImportPath:        importPath,
			Directory:         "/src/p/q",
			ForTest:           forTest,
			GoFiles:           []string{"g.go"},
			CgoFiles:          []string{"cgo.go"},
			CFiles:            []string{"c.c"},
			CxxFiles:          []string{"cxx.cc"},
			HFiles:            []string{"h.h"},
			SFiles:            []string{"s.s"},
			SysoFiles:         []string{"o.syso"},
			EmbedFiles:        []string{"static/e.txt"},
			IgnoredGoFiles:    []string{"ig.go", "ig_test.go"},
			IgnoredOtherFiles: []string{"io.c"},
			TestGoFiles:       []string{"t_test.go"},
			XTestGoFiles:      []string{"x_test.go"},
			TestEmbedFiles:    []string{"te.txt"},
			XTestEmbedFiles:   []string{"xe.txt"},
		}
	}
	held := func(importPath string, files ...string) map[string]string {
		want := map[string]string{}
		for _, file := range files {
			want[importPath+"/"+file] = filepath.Join("/src/p/q", file)
		}
		return want
	}
	// A package's own test fields name files go lists elsewhere, in its test variants' GoFiles, so none of them is
	// held under the package itself.
	scenarios := []struct {
		name   string
		listed *listedPackage
		want   map[string]string
	}{
		{
			"a package",
			every("p/q", ""),
			held("p/q", "g.go", "cgo.go", "c.c", "cxx.cc", "h.h", "s.s", "o.syso", "static/e.txt", "ig.go", "io.c"),
		},
		{
			"its test variant, named as the package",
			every("p/q [p/q.test]", "p/q"),
			held(
				"p/q",
				"g.go",
				"cgo.go",
				"c.c",
				"cxx.cc",
				"h.h",
				"s.s",
				"o.syso",
				"static/e.txt",
				"ig.go",
				"ig_test.go",
				"io.c",
			),
		},
		{
			"its external test variant, named for itself",
			every("p/q_test [p/q.test]", "p/q"),
			held(
				"p/q_test",
				"g.go",
				"cgo.go",
				"c.c",
				"cxx.cc",
				"h.h",
				"s.s",
				"o.syso",
				"static/e.txt",
				"ig.go",
				"ig_test.go",
				"io.c",
			),
		},
	}
	for _, scenario := range scenarios {
		if got := scenario.listed.files(); !maps.Equal(got, scenario.want) {
			test.Errorf("files of %s %v, want %v", scenario.name, got, scenario.want)
		}
	}
}

func TestAStandardPackageAPackageWithNoDirectoryAndATestMainContributeNoFiles(test *testing.T) {
	test.Parallel()
	scenarios := []struct {
		name   string
		listed *listedPackage
	}{
		{"a standard package", &listedPackage{
			ImportPath: "fmt",
			Directory:  "/usr/local/go/src/fmt",
			Standard:   true,
			GoFiles:    []string{"print.go"},
		}},
		{"a package with no directory", &listedPackage{ImportPath: "p/q", GoFiles: []string{"g.go"}}},
		{
			"a generated test main",
			&listedPackage{ImportPath: "p/q.test", Directory: "/src/p/q", GoFiles: []string{"_testmain.go"}},
		},
	}
	for _, scenario := range scenarios {
		if got := scenario.listed.files(); len(got) != 0 {
			test.Errorf("%s contributed %v, want no files", scenario.name, got)
		}
	}
}

func TestReadListingReadsThePackagesTheModuleAndTheWorkspace(test *testing.T) {
	test.Parallel()
	canned := newListingTestCannedRunner(listingTestOutput, "example.test/m\n", "/work/tree/go.work\n")
	held, readError := readListing(listingTestRoot, canned.run)
	if readError != nil {
		test.Fatal(readError)
	}
	if held.module != "example.test/m" || held.workspace != "/work/tree/go.work" {
		test.Errorf(
			"module %q and workspace %q, want example.test/m and /work/tree/go.work",
			held.module,
			held.workspace,
		)
	}
	wantOrder := []string{
		"example.test/m/a",
		"example.test/m/a.test",
		"example.test/m/a [example.test/m/a.test]",
		"fmt",
	}
	if got := listingTestImportPaths(held.ordered); !slices.Equal(got, wantOrder) {
		test.Errorf("packages %q, want %q in the order go printed them", got, wantOrder)
	}
	for _, listed := range held.ordered {
		if held.byName[listed.ImportPath] != listed {
			test.Errorf("%s isn't held by its own name", listed.ImportPath)
		}
	}
	listed := held.byName["example.test/m/a"]
	if listed.Directory != "/work/tree/a" || listed.Name != "a" || !slices.Equal(listed.GoFiles, []string{"a.go"}) ||
		!slices.Equal(listed.Imports, []string{"fmt"}) || !slices.Equal(listed.Deps, []string{"fmt"}) {
		test.Errorf("package a decoded as %+v", listed)
	}
	if listed.Module == nil ||
		listed.Module.Path != "example.test/m" ||
		!listed.Module.Main ||
		listed.Module.GoMod != "/work/tree/go.mod" {
		test.Errorf("package a's module decoded as %+v", listed.Module)
	}
	testMain := held.byName["example.test/m/a.test"]
	if !slices.Equal(testMain.Deps, []string{"example.test/m/a [example.test/m/a.test]", "fmt"}) {
		test.Errorf("the test main's deps %q, want the variant under its bracketed name and fmt", testMain.Deps)
	}
	variant := held.byName["example.test/m/a [example.test/m/a.test]"]
	if variant.ForTest != "example.test/m/a" || !slices.Equal(variant.TestGoFiles, []string{"a_test.go"}) ||
		variant.Error == nil || variant.Error.Error != "a could not load" {
		test.Errorf("the test variant decoded as %+v", variant)
	}
	standard := held.byName["fmt"]
	if !standard.Standard || len(standard.DepsErrors) != 1 || standard.DepsErrors[0].Error != "a deps error" {
		test.Errorf("fmt decoded as %+v", standard)
	}
	if len(canned.directories) != 3 {
		test.Fatalf("readListing ran %d commands, want the list, the module and the workspace", len(canned.directories))
	}
	for _, directory := range canned.directories {
		if directory != listingTestRoot {
			test.Errorf("a command ran in %q, want the tree's root %q", directory, listingTestRoot)
		}
	}
}

func TestReadListingNamesTheFirstModuleGoPrints(test *testing.T) {
	test.Parallel()
	scenarios := []struct {
		name   string
		output string
	}{
		{"one module", "example.test/m\n"},
		{"one module with no newline", "example.test/m"},
		{"a workspace of two modules", "example.test/m\nexample.test/other\n"},
	}
	for _, scenario := range scenarios {
		canned := newListingTestCannedRunner(listingTestOutput, scenario.output, "\n")
		held, readError := readListing(listingTestRoot, canned.run)
		if readError != nil {
			test.Fatalf("%s: %v", scenario.name, readError)
		}
		if held.module != "example.test/m" {
			test.Errorf("%s: module %q, want example.test/m", scenario.name, held.module)
		}
	}
}

func TestReadListingHoldsNoWorkspaceWhenGoSaysItHasNone(test *testing.T) {
	test.Parallel()
	scenarios := []struct {
		name   string
		output string
		want   string
	}{
		{"a workspace file", "/work/tree/go.work\n", "/work/tree/go.work"},
		{"an empty answer", "", ""},
		{"a blank line", "\n", ""},
		{"off", "off\n", ""},
	}
	for _, scenario := range scenarios {
		canned := newListingTestCannedRunner(listingTestOutput, "example.test/m\n", scenario.output)
		held, readError := readListing(listingTestRoot, canned.run)
		if readError != nil {
			test.Fatalf("%s: %v", scenario.name, readError)
		}
		if held.workspace != scenario.want {
			test.Errorf("%s: workspace %q, want %q", scenario.name, held.workspace, scenario.want)
		}
	}
}

func TestReadListingRefusesWhatGoCannotAnswer(test *testing.T) {
	test.Parallel()
	failure := errors.New("go says no")
	scenarios := []struct {
		name  string
		setup func(canned *cannedRunner)
		want  string
	}{
		{
			"the list fails",
			func(canned *cannedRunner) { canned.failures[listingListCommand] = failure },
			"go list -deps -test ./...",
		},
		{
			"the module fails",
			func(canned *cannedRunner) { canned.failures[listingModuleCommand] = failure },
			"go list -m",
		},
		{
			"the workspace fails",
			func(canned *cannedRunner) { canned.failures[listingWorkspaceCommand] = failure },
			"go env GOWORK",
		},
		{
			"the module is named by nothing",
			func(canned *cannedRunner) { canned.answers[listingModuleCommand] = "\n" },
			"named no module",
		},
		{"an object is cut short", func(canned *cannedRunner) {
			canned.answers[listingListCommand] = `{"ImportPath": "a"}` + "\n" + `{"ImportPath": `
		}, "go list output"},
		{"a field has the wrong type", func(canned *cannedRunner) {
			canned.answers[listingListCommand] = `{"ImportPath": 5}`
		}, "go list output"},
	}
	for _, scenario := range scenarios {
		canned := newListingTestCannedRunner(listingTestOutput, "example.test/m\n", "off\n")
		scenario.setup(canned)
		held, readError := readListing(listingTestRoot, canned.run)
		if readError == nil {
			test.Errorf("%s: readListing returned %+v and no error", scenario.name, held)
			continue
		}
		if !strings.Contains(readError.Error(), scenario.want) {
			test.Errorf("%s: error %q, want it to say %q", scenario.name, readError, scenario.want)
		}
	}
}

// The fields the listing decodes are exactly the fields it asks go for: one it decodes and never asks for would stay
// empty with no sign, and a key built on it would hold nothing of it.
func TestListedFieldsAskForEveryFieldTheListingReads(test *testing.T) {
	test.Parallel()
	asked := strings.Split(strings.TrimPrefix(listedFields, "-json="), ",")
	var decoded []string
	listedType := reflect.TypeOf(listedPackage{})
	for index := range listedType.NumField() {
		field := listedType.Field(index)
		// A field renamed from go's own name says go's name in its json tag.
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name == "" {
			name = field.Name
		}
		decoded = append(decoded, name)
	}
	slices.Sort(asked)
	slices.Sort(decoded)
	if !slices.Equal(asked, decoded) {
		test.Errorf("go is asked for %q and the listing decodes %q, want the same fields", asked, decoded)
	}
}

func TestAClosureOfAPackageWithTestsIsItsGeneratedMainsDeps(test *testing.T) {
	test.Parallel()
	held := newListingTestHeld(
		&listedPackage{ImportPath: "p", Deps: []string{"r"}},
		&listedPackage{ImportPath: "p.test", Deps: []string{"p [p.test]", "q", "r"}},
		&listedPackage{ImportPath: "p [p.test]", ForTest: "p"},
		&listedPackage{ImportPath: "q"},
		&listedPackage{ImportPath: "r"},
	)
	got, closureError := held.closureOf("p")
	if closureError != nil {
		test.Fatal(closureError)
	}
	want := []string{"p.test", "p [p.test]", "q", "r"}
	if paths := listingTestImportPaths(got); !slices.Equal(paths, want) {
		test.Errorf(
			"closure %q, want the generated main then its deps, the variant by its bracketed name: %q",
			paths,
			want,
		)
	}
}

func TestAClosureOfAPackageWithNoTestsIsThePackageAndItsDeps(test *testing.T) {
	test.Parallel()
	held := newListingTestHeld(
		&listedPackage{ImportPath: "q", Deps: []string{"r"}},
		&listedPackage{ImportPath: "r"},
	)
	scenarios := []struct {
		importPath string
		want       []string
	}{
		{"q", []string{"q", "r"}},
		{"r", []string{"r"}},
	}
	for _, scenario := range scenarios {
		got, closureError := held.closureOf(scenario.importPath)
		if closureError != nil {
			test.Fatal(closureError)
		}
		if paths := listingTestImportPaths(got); !slices.Equal(paths, scenario.want) {
			test.Errorf("closure of %s %q, want %q", scenario.importPath, paths, scenario.want)
		}
	}
}

func TestAClosureRefusesAPackageGoDidNotListOrCouldNotLoad(test *testing.T) {
	test.Parallel()
	held := newListingTestHeld(
		&listedPackage{ImportPath: "missing-dep", Deps: []string{"zzz"}},
		&listedPackage{ImportPath: "broken", Error: &listedError{Error: "cannot load broken"}},
		&listedPackage{ImportPath: "imports-broken", Deps: []string{"broken"}},
		&listedPackage{ImportPath: "tested.test", Deps: []string{"tested [tested.test]"}},
		&listedPackage{
			ImportPath: "tested [tested.test]",
			ForTest:    "tested",
			Error:      &listedError{Error: "cannot load the variant"},
		},
	)
	scenarios := []struct {
		importPath string
		want       []string
	}{
		{"nope", []string{"doesn't list nope"}},
		{"missing-dep", []string{"missing-dep depends on zzz", "doesn't list"}},
		{"broken", []string{"broken's closure holds broken", "cannot load broken"}},
		{"imports-broken", []string{"imports-broken's closure holds broken", "cannot load broken"}},
		{"tested", []string{"tested's closure holds tested [tested.test]", "cannot load the variant"}},
	}
	for _, scenario := range scenarios {
		got, closureError := held.closureOf(scenario.importPath)
		if closureError == nil {
			test.Errorf("closure of %s is %q, want an error", scenario.importPath, listingTestImportPaths(got))
			continue
		}
		for _, want := range scenario.want {
			if !strings.Contains(closureError.Error(), want) {
				test.Errorf("error for %s is %q, want it to say %q", scenario.importPath, closureError, want)
			}
		}
	}
}
