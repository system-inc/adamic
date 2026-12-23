package unit_key

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/closure"
	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// readsModule is the module path of every fixture of this file.
const readsModule = "example.test/m"

// readsKeyer is a Keyer over the checkout of repository's `HEAD`, which must be clean: its tree opened through git, and
// a listing that holds module and packages as the test hands them, with no go run. A package's Dir is given from the
// root and made absolute here, "." for the root package. It holds no reads lines until readsWithExecutors gives some.
func readsKeyer(test *testing.T, repository gate_fixture.Repository, packages []*listedPackage) *Keyer {
	test.Helper()
	tree, treeError := OpenTree(repository.Root, closure.RunCommand)
	if treeError != nil {
		test.Fatal(treeError)
	}
	keyer := &Keyer{
		tree:       tree,
		listing:    &listing{module: readsModule, byName: map[string]*listedPackage{}},
		run:        closureTestRunner,
		compilers:  map[string][]string{},
		closures:   map[string]*packageClosure{},
		moduleKeys: map[string]moduleKeying{},
	}
	for _, listed := range packages {
		placed := *listed
		if placed.Directory != "" && !filepath.IsAbs(placed.Directory) {
			placed.Directory = filepath.Join(tree.Root(), filepath.FromSlash(placed.Directory))
		}
		keyer.listing.ordered = append(keyer.listing.ordered, &placed)
		keyer.listing.byName[placed.ImportPath] = &placed
	}
	return keyer
}

// readsWithExecutors is a Keyer over the same tree and listing as keyer that holds the reads lines of the base's and
// the candidate's executors.txt. It shares the tree rather than opening one, so keyers made side by side never run git
// in one repository at once, which could race on its index.
func readsWithExecutors(test *testing.T, keyer *Keyer, base string, candidate string) *Keyer {
	test.Helper()
	with := &Keyer{
		tree:       keyer.tree,
		listing:    keyer.listing,
		run:        closureTestRunner,
		compilers:  map[string][]string{},
		closures:   map[string]*packageClosure{},
		moduleKeys: map[string]moduleKeying{},
	}
	for _, content := range []string{base, candidate} {
		entries, entriesError := readsEntries("an executors.txt of the test", []byte(content))
		if entriesError != nil {
			test.Fatal(entriesError)
		}
		with.executors = append(with.executors, executorsSource{entries: entries})
	}
	return with
}

// readsPinGitlink commits a gitlink at path pinned to commit, as the index holds a submodule, with an empty directory
// there as an uninitialized submodule leaves. It only writes the index and commits it, so it is the last write to a
// repository before its tree is opened.
func readsPinGitlink(test *testing.T, repository gate_fixture.Repository, path string, commit string) {
	test.Helper()
	if makeError := os.MkdirAll(filepath.Join(repository.Root, filepath.FromSlash(path)), 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	repository.Git("update-index", "--add", "--cacheinfo", "160000,"+commit+","+path)
	repository.Git("commit", "--quiet", "--message", "pin "+path)
}

// readsExpectList fails the test when got isn't want, in order. A nil list and an empty one are the same.
func readsExpectList(test *testing.T, what string, got []string, want []string) {
	test.Helper()
	if !slices.Equal(got, want) {
		test.Errorf("%s is %q, want %q", what, got, want)
	}
}

func TestAReadsLineIsOneOfFourShapes(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name string
		text string
		want readsLine
	}{
		{"a glob", "reads go/a testdata/*", readsLine{directory: "go/a", path: "testdata/*", kind: readsGlob}},
		{
			"a list",
			"reads go/a lists/reads.txt listed",
			readsLine{directory: "go/a", path: "lists/reads.txt", kind: readsListed},
		},
		{
			"a glob of names",
			"reads go/a names/* paths",
			readsLine{directory: "go/a", path: "names/*", kind: readsPaths},
		},
		{
			"a generated list",
			"reads go/a gen.json generated",
			readsLine{directory: "go/a", path: "gen.json", kind: readsGenerated},
		},
		{
			"extra white space",
			"  reads\tgo/a   data/*  ",
			readsLine{directory: "go/a", path: "data/*", kind: readsGlob},
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			got, isReads, lineError := readsLineOf("executors.txt", row.text)
			if lineError != nil {
				test.Fatal(lineError)
			}
			if !isReads || got != row.want {
				test.Errorf("readsLineOf(%q) = %+v, isReads %v, want %+v", row.text, got, isReads, row.want)
			}
		})
	}
}

func TestAReadsLineIsNotOneWhenItIsAnotherWordTwoFieldsOrAComment(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name string
		text string
	}{
		{"a line of another word", "executor go/a data/*"},
		{"a line of two fields", "reads go/a"},
		{"a line of one field", "reads"},
		{"a comment", "# reads go/a data/*"},
		{"a comment with its mark attached", "#reads go/a data/*"},
		{"a blank line", ""},
		{"a word that only starts with reads", "readsx go/a data/*"},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			got, isReads, lineError := readsLineOf("executors.txt", row.text)
			if lineError != nil || isReads || got != (readsLine{}) {
				test.Errorf(
					"readsLineOf(%q) = %+v, %v, %v, want no reads line and no error",
					row.text,
					got,
					isReads,
					lineError,
				)
			}
		})
	}
}

func TestAReadsLineWithAnUnknownFourthWordOrAFifthIsTheLinesError(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name string
		text string
	}{
		{"a fourth word that is none of the three", "reads go/a data/* bogus"},
		{"a fourth word spelled with a capital", "reads go/a data/* Listed"},
		{"a fifth word", "reads go/a data/* listed extra"},
		{"two of the three", "reads go/a data/* paths generated"},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			got, isReads, lineError := readsLineOf("the base's executors.txt", row.text)
			if !isReads || lineError == nil {
				test.Fatalf(
					"readsLineOf(%q) = %+v, isReads %v, error %v, want a reads line and an error",
					row.text,
					got,
					isReads,
					lineError,
				)
			}
			if got.directory != "go/a" || got.path != "data/*" {
				test.Errorf("the refused line is %+v, want its directory go/a and its path data/*", got)
			}
			for _, wanted := range []string{"the base's executors.txt", "go/a", row.text} {
				if !strings.Contains(lineError.Error(), wanted) {
					test.Errorf("the error %q doesn't name %q", lineError, wanted)
				}
			}
		})
	}
}

func TestAReadsEntriesGroupEachDirectorysLinesInTheFilesOrder(test *testing.T) {
	test.Parallel()
	content := "# a comment\n" +
		"reads go/a testdata/*\n" +
		"executor go/a something/else\n" +
		"reads go/b lists/b.txt listed\n" +
		"reads go/a names/* paths\n" +
		"reads go/a generated.json generated\n" +
		"reads go/a more/*\n" +
		"reads go/a\n"
	got, entriesError := readsEntries("executors.txt", []byte(content))
	if entriesError != nil {
		test.Fatal(entriesError)
	}
	want := map[string]readsEntry{
		"go/a": {
			patterns:  []string{"testdata/*", "more/*"},
			names:     []string{"names/*"},
			generated: []string{"generated.json"},
		},
		"go/b": {lists: []string{"lists/b.txt"}},
	}
	if !reflect.DeepEqual(got, want) {
		test.Errorf("readsEntries = %+v, want %+v", got, want)
	}
}

func TestAReadsEntriesEndADirectorysReadsAtItsFirstBadLineWhileAnotherDirectoryReadsOn(test *testing.T) {
	test.Parallel()
	content := "reads go/a one/*\n" +
		"reads go/a two/* bogus\n" +
		"reads go/a three/*\n" +
		"reads go/a four/* also bogus\n" +
		"reads go/b ok/*\n"
	got, entriesError := readsEntries("executors.txt", []byte(content))
	if entriesError != nil {
		test.Fatal(entriesError)
	}
	refused := got["go/a"]
	if refused.grammarError == nil {
		test.Fatalf("go/a's entry %+v holds no error, want the error of its second line", refused)
	}
	if !strings.Contains(refused.grammarError.Error(), "two/* bogus") ||
		strings.Contains(refused.grammarError.Error(), "four/*") {
		test.Errorf("go/a's error is %q, want the first bad line's, not a later one's", refused.grammarError)
	}
	if other := got["go/b"]; other.grammarError != nil || !slices.Equal(other.patterns, []string{"ok/*"}) {
		test.Errorf("go/b's entry is %+v, want its line read on", other)
	}
}

// A reads line can be long when a list of paths is spelled on it, and a scanner's default limit would end the file
// there.
func TestAReadsEntriesReadALineLongerThanAScannersDefaultLimit(test *testing.T) {
	test.Parallel()
	glob := strings.Repeat("x", 100*1024)
	got, entriesError := readsEntries("executors.txt", []byte("reads go/a "+glob+"\n"))
	if entriesError != nil {
		test.Fatal(entriesError)
	}
	if patterns := got["go/a"].patterns; len(patterns) != 1 || patterns[0] != glob {
		test.Errorf("go/a's patterns hold %d entries, want its one long glob", len(patterns))
	}
}

func TestAWithinIsTheRangeOfSortedFilesThatStartWithAPrefix(test *testing.T) {
	test.Parallel()
	files := []string{"a/b", "a/c", "ab", "b/x", "b/y"}
	for _, row := range []struct {
		prefix string
		want   []string
	}{
		{"a/", []string{"a/b", "a/c"}},
		{"a", []string{"a/b", "a/c", "ab"}},
		{"b/", []string{"b/x", "b/y"}},
		{"b/x", []string{"b/x"}},
		{"", files},
		{"0", nil},
		{"c", nil},
		{"a/d", nil},
	} {
		readsExpectList(test, fmt.Sprintf("within(files, %q)", row.prefix), within(files, row.prefix), row.want)
	}
}

func TestAMatchTrackedMatchesAGlobAsTheGateReadsIt(test *testing.T) {
	test.Parallel()
	files := []string{"README.md", "a/b/c.go", "a/b/c.txt", "a/x.txt", "a/x.txt.bak", "a/xy.txt", "a/y.log", "b/x.txt"}
	slices.Sort(files)
	for _, row := range []struct {
		name string
		glob string
		want []string
	}{
		{"a star spans directories", "a/*.txt", []string{"a/b/c.txt", "a/x.txt", "a/xy.txt"}},
		{"a star at the start", "*.txt", []string{"a/b/c.txt", "a/x.txt", "a/xy.txt", "b/x.txt"}},
		{"a star alone is every file", "*", files},
		{"a question mark is one character", "a/?.txt", []string{"a/x.txt"}},
		{"two question marks are two characters", "a/??.txt", []string{"a/xy.txt"}},
		{"a class is one of its characters", "a/[xy].txt", []string{"a/x.txt"}},
		{"a glob with no wildcard is only the path it spells", "a/x.txt", []string{"a/x.txt"}},
		{"a glob with no wildcard that no file spells", "a/missing.txt", nil},
		{"a glob matches only paths that start with its literal head", "b/*", []string{"b/x.txt"}},
		{"a glob whose head no file starts with", "c/*", nil},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			readsExpectList(
				test,
				fmt.Sprintf("matchTracked(files, %q)", row.glob),
				matchTracked(files, row.glob),
				row.want,
			)
		})
	}
}

// A backslash escapes the character after it, so the head a glob spells literally stops at it, and a path that holds
// the escaped character is still tried.
func TestAMatchTrackedStopsTheLiteralHeadAtABackslash(test *testing.T) {
	test.Parallel()
	files := []string{"a/*.txt", "a/b.txt"}
	readsExpectList(test, "matchTracked(files, an escaped star)", matchTracked(files, `a/\*.txt`), []string{"a/*.txt"})
}

// readsOwnedFiles are the files of a module of a root package, a package a, its package a/b below it, and directories
// that are no package, each file named by what it is to ownership.
func readsOwnedFiles() map[string]string {
	return map[string]string{
		"go.mod":                   "module example.test/m\n\ngo 1.21\n",
		"go.sum":                   "sum\n",
		"go.work":                  "go 1.21\n",
		"go.work.sum":              "worksum\n",
		"main.go":                  "package m\n",
		"main_test.go":             "package m\n",
		"README.md":                "readme\n",
		"notes/deep.txt":           "no package holds this\n",
		"a/a.go":                   "package a\n",
		"a/cgo.go":                 "package a\n",
		"a/c.c":                    "int c;\n",
		"a/cxx.cc":                 "int cxx;\n",
		"a/c.h":                    "int h;\n",
		"a/s.s":                    "// s\n",
		"a/sys.syso":               "syso\n",
		"a/embed.txt":              "embedded\n",
		"a/a_test.go":              "package a\n",
		"a/a_x_test.go":            "package a_test\n",
		"a/testdata/embedded.txt":  "a test embeds this\n",
		"a/testdata/xembedded.txt": "an external test embeds this\n",
		"a/fixture.sh":             "echo fixture\n",
		"a/testdata/in.txt":        "input\n",
		"a/testdata/deep/more.txt": "more input\n",
		"a/b/b.go":                 "package b\n",
		"a/b/data.txt":             "data\n",
		"a/b/c/leaf.txt":           "no package of its own\n",
		"notpkg/f.txt":             "f\n",
		"gen/f.txt":                "f\n",
		"spacey/f.txt":             "f\n",
		"mx/f.txt":                 "f\n",
		"otherpkg/f.txt":           "f\n",
		"empty/f.txt":              "f\n",
	}
}

// readsOwnedPackages are the packages a root package, a and a/b of readsOwnedFiles, each with the files go lists for
// it.
func readsOwnedPackages() []*listedPackage {
	return []*listedPackage{
		{ImportPath: readsModule, Directory: ".", GoFiles: []string{"main.go"}, TestGoFiles: []string{"main_test.go"}},
		{
			ImportPath:      readsModule + "/a",
			Directory:       "a",
			GoFiles:         []string{"a.go"},
			CgoFiles:        []string{"cgo.go"},
			CFiles:          []string{"c.c"},
			CxxFiles:        []string{"cxx.cc"},
			HFiles:          []string{"c.h"},
			SFiles:          []string{"s.s"},
			SysoFiles:       []string{"sys.syso"},
			EmbedFiles:      []string{"embed.txt"},
			TestGoFiles:     []string{"a_test.go"},
			XTestGoFiles:    []string{"a_x_test.go"},
			TestEmbedFiles:  []string{"testdata/embedded.txt"},
			XTestEmbedFiles: []string{"testdata/xembedded.txt"},
		},
		{ImportPath: readsModule + "/a/b", Directory: "a/b", GoFiles: []string{"b.go"}},
	}
}

// readsOwnedWant is the files each package directory owns in readsOwnedFiles: the ones its own listing doesn't hold.
var readsOwnedWant = map[string][]string{
	".":   {"README.md"},
	"a":   {"a/fixture.sh", "a/testdata/deep/more.txt", "a/testdata/in.txt"},
	"a/b": {"a/b/c/leaf.txt", "a/b/data.txt"},
}

func TestAnOwnedFileBelongsToItsNearestPackageAndNeverToOneWhoseListingHoldsIt(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(readsOwnedFiles())
	keyer := readsKeyer(test, repository, readsOwnedPackages())
	got, ownedError := keyer.ownedFiles()
	if ownedError != nil {
		test.Fatal(ownedError)
	}
	if !reflect.DeepEqual(got, readsOwnedWant) {
		test.Errorf("ownedFiles = %q, want %q", got, readsOwnedWant)
	}
	// A file in a directory that is no package, below the root, belongs to no one: the root owns only the files
	// directly in it, and the module files, which every closure names, are never anyone's.
	for _, owned := range got {
		for _, file := range owned {
			if file == "notes/deep.txt" || moduleFiles[file] {
				test.Errorf("%s is owned, want it no one's", file)
			}
		}
	}
}

// go list ./... also prints a package's test variants, each test binary's generated main, other modules' packages and
// packages whose directory the checkout doesn't hold. None of them is a package of the tree, so none gives a directory
// its files, and the answer is the same as without them.
func TestAnOwnedFileIsNotMadeByAVariantAGeneratedMainAnotherModuleOrADirectoryOutsideTheTree(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(readsOwnedFiles())
	packages := append(readsOwnedPackages(),
		&listedPackage{
			ImportPath: "fmt",
			Directory:  "/usr/local/go/src/fmt",
			Standard:   true,
			GoFiles:    []string{"print.go"},
		},
		&listedPackage{
			ImportPath: readsModule + "/a [" + readsModule + "/a.test]",
			ForTest:    readsModule + "/a",
			Directory:  "notpkg",
			GoFiles:    []string{"a.go"},
		},
		&listedPackage{ImportPath: readsModule + "/a.test", Directory: "gen", GoFiles: []string{"_testmain.go"}},
		&listedPackage{
			ImportPath: readsModule + "/spacey [" + readsModule + "/spacey.test]",
			Directory:  "spacey",
			GoFiles:    []string{"s.go"},
		},
		&listedPackage{ImportPath: "example.test/mx", Directory: "mx", GoFiles: []string{"x.go"}},
		&listedPackage{ImportPath: "other.test/x", Directory: "otherpkg", GoFiles: []string{"x.go"}},
		&listedPackage{ImportPath: readsModule + "/empty", Directory: ""},
		// A package of the module whose directory lies outside the checkout, as a replaced module's does.
		&listedPackage{ImportPath: readsModule + "/elsewhere", Directory: test.TempDir(), GoFiles: []string{"e.go"}},
	)
	keyer := readsKeyer(test, repository, packages)
	got, ownedError := keyer.ownedFiles()
	if ownedError != nil {
		test.Fatal(ownedError)
	}
	if !reflect.DeepEqual(got, readsOwnedWant) {
		test.Errorf("ownedFiles = %q, want %q", got, readsOwnedWant)
	}
}

// A submodule's files are not the tree's tracked paths, and its gitlink is a path like a file: it belongs to the
// nearest package above it, which reads it at its commit (readsOf), and to no one when no package lies above it.
func TestAGitlinkPathIsOwnedByItsNearestPackageAndAnyAboveNoPackageByNone(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(map[string]string{
		"go.mod":       "module example.test/m\n\ngo 1.21\n",
		"a/a.go":       "package a\n",
		"a/a_test.go":  "package a\n",
		"loose/x.txt":  "x\n",
		"loose/y.txt":  "y\n",
		"a/data/z.txt": "z\n",
	})
	readsPinGitlink(test, repository, "a/sub", "1111111111111111111111111111111111111111")
	keyer := readsKeyer(test, repository, []*listedPackage{
		{ImportPath: readsModule + "/a", Directory: "a", GoFiles: []string{"a.go"}, TestGoFiles: []string{"a_test.go"}},
	})
	if commit := keyer.tree.Gitlinks()["a/sub"]; commit != "1111111111111111111111111111111111111111" {
		test.Fatalf("the tree pins a/sub at %q, want the commit the test pinned", commit)
	}
	got, ownedError := keyer.ownedFiles()
	if ownedError != nil {
		test.Fatal(ownedError)
	}
	want := map[string][]string{"a": {"a/data/z.txt", "a/sub"}}
	if !reflect.DeepEqual(got, want) {
		test.Errorf("ownedFiles = %q, want %q", got, want)
	}
}

// readsDeclaredFiles are the files the declared reads of package a and b are matched against.
func readsDeclaredFiles() map[string]string {
	return map[string]string{
		"go.mod":                "module example.test/m\n\ngo 1.21\n",
		"a/a.go":                "package a\n",
		"a/a_test.go":           "package a\n",
		"a/testdata/own.txt":    "own\n",
		"b/b.go":                "package b\n",
		"b/testdata/b.txt":      "b\n",
		"shared/one.txt":        "one\n",
		"shared/two.log":        "two\n",
		"shared/deep/three.txt": "three\n",
		"lists/reads.txt":       "# the paths\n\nshared/one.txt\nshared/missing.txt\n",
		"gen/generated.json":    `{"files":[{"under":"shared/deep/"}]}`,
		"gen/bad.json":          `{"files":[{"path":"a/../x"}]}`,
		"names/x1.dat":          "1\n",
		"names/x2.dat":          "2\n",
	}
}

func readsDeclaredPackages() []*listedPackage {
	return []*listedPackage{
		{ImportPath: readsModule + "/a", Directory: "a", GoFiles: []string{"a.go"}, TestGoFiles: []string{"a_test.go"}},
		{ImportPath: readsModule + "/b", Directory: "b", GoFiles: []string{"b.go"}},
	}
}

func TestADeclaredReadIsWhatTheReadsLinesOfBothExecutorsFilesNameForAPackage(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(readsDeclaredFiles())
	opened := readsKeyer(test, repository, readsDeclaredPackages())
	for _, row := range []struct {
		name      string
		base      string
		candidate string
		directory string
		reads     []string
		names     []string
		whole     bool
	}{
		{name: "no line reads the package's own files", directory: "a", reads: []string{"a/testdata/own.txt"}},
		{
			name:      "a glob reads its matches, a star spanning directories",
			base:      "reads a shared/*.txt\n",
			directory: "a",
			reads:     []string{"a/testdata/own.txt", "shared/deep/three.txt", "shared/one.txt"},
		},
		{
			name:      "a listed line reads the list and each tracked path it names",
			base:      "reads a lists/reads.txt listed\n",
			directory: "a",
			reads:     []string{"a/testdata/own.txt", "lists/reads.txt", "shared/one.txt"},
		},
		{
			name:      "a generated line reads its list and the files its list bounds",
			base:      "reads a gen/generated.json generated\n",
			directory: "a",
			reads:     []string{"a/testdata/own.txt", "gen/generated.json", "shared/deep/three.txt"},
		},
		{
			name: "a generated line whose list can't be read as the reader knows it reads the whole tree",
			base: "reads a gen/bad.json generated\n", directory: "a", whole: true,
		},
		{
			name: "a generated line whose list isn't in the tree reads the whole tree",
			base: "reads a gen/nothing.json generated\n", directory: "a", whole: true,
		},
		{
			name:      "a paths line holds its matches by name and reads none",
			base:      "reads a names/* paths\n",
			directory: "a",
			reads:     []string{"a/testdata/own.txt"},
			names:     []string{"names/x1.dat", "names/x2.dat"},
		},
		{
			name:      "a path another line reads isn't held by name",
			base:      "reads a names/x1.dat\n",
			candidate: "reads a names/* paths\n",
			directory: "a",
			reads:     []string{"a/testdata/own.txt", "names/x1.dat"},
			names:     []string{"names/x2.dat"},
		},
		{
			name:      "the candidate's lines add to the base's",
			base:      "reads a shared/one.txt\n",
			candidate: "reads a shared/two.log\n",
			directory: "a",
			reads:     []string{"a/testdata/own.txt", "shared/one.txt", "shared/two.log"},
		},
		{
			name: "a line of another package is none of this one's", base: "reads b shared/*\n", directory: "a",
			reads: []string{"a/testdata/own.txt"},
		},
		{
			name: "a package reads the lines that name it", base: "reads b shared/one.txt\n", directory: "b",
			reads: []string{"b/testdata/b.txt", "shared/one.txt"},
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			keyer := readsWithExecutors(test, opened, row.base, row.candidate)
			reads, names, declaredError := keyer.declaredReads(row.directory, false)
			if declaredError != nil {
				test.Fatal(declaredError)
			}
			wantReads := row.reads
			if row.whole {
				wantReads = keyer.tree.Paths()
			}
			readsExpectList(test, "the reads", reads, wantReads)
			readsExpectList(test, "the names", names, row.names)
		})
	}
}

func TestADeclaredReadIsTheErrorOfALineTheGrammarRefuses(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(readsDeclaredFiles())
	opened := readsKeyer(test, repository, readsDeclaredPackages())
	for _, row := range []struct {
		name      string
		base      string
		candidate string
		directory string
		refused   bool
	}{
		{"a bad line of the base", "reads a shared/* bogus\n", "", "a", true},
		{"a bad line of the candidate", "", "reads a shared/* listed extra\n", "a", true},
		{
			"a bad line after good ones",
			"reads a shared/one.txt\nreads a x bogus\nreads a shared/two.log\n",
			"",
			"a",
			true,
		},
		{"a bad line of another package", "reads b shared/* bogus\n", "", "a", false},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			keyer := readsWithExecutors(test, opened, row.base, row.candidate)
			_, _, declaredError := keyer.declaredReads(row.directory, false)
			if (declaredError != nil) != row.refused {
				test.Errorf(
					"declaredReads(%q) error is %v, want an error: %v",
					row.directory,
					declaredError,
					row.refused,
				)
			}
			_, readsError := keyer.readsOf(row.directory, nil, nil)
			if (readsError != nil) != row.refused {
				test.Errorf("readsOf(%q) error is %v, want an error: %v", row.directory, readsError, row.refused)
			}
		})
	}
}

func TestAGeneratedReadIsTheWholeTreeWhenItsListIsNotATrackedFile(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(map[string]string{"data/one.txt": "one\n", "lists/tracked.json": `{"files":[]}`})
	// A list on disk the index doesn't hold, which only the working tree has.
	if writeError := os.WriteFile(
		filepath.Join(repository.Root, "lists", "untracked.json"),
		[]byte(`{"files":[]}`),
		0o644,
	); writeError != nil {
		test.Fatal(writeError)
	}
	keyer := readsKeyer(test, repository, nil)
	files := keyer.tree.Paths()
	for _, list := range []string{"lists/missing.json", "lists/untracked.json"} {
		if reads, whole := keyer.generatedReads(list, files); !whole || reads != nil {
			test.Errorf("generatedReads(%s) = %q, whole %v, want the whole tree", list, reads, whole)
		}
	}
	reads, whole := keyer.generatedReads("lists/tracked.json", files)
	if whole {
		test.Errorf("generatedReads of a tracked list is the whole tree, want %q", []string{"lists/tracked.json"})
	}
	readsExpectList(test, "the reads of an empty tracked list", reads, []string{"lists/tracked.json"})
}

func TestAGeneratedReadIsTheListItsNamedPathsAndEveryTrackedFileUnderItsUnders(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(map[string]string{
		"data/one.txt":    "one\n",
		"data/two.txt":    "two\n",
		"data/sub/a.json": "{}\n",
		"data/sub/b.txt":  "b\n",
		"data/subx/c.txt": "c\n",
		"other/z.txt":     "z\n",
		"lists/valid.json": `{"maxFiles":9,"files":[` +
			`{"path":"data/one.txt","suffix":".txt","maxBytes":10},` +
			`{"path":"data/absent.txt"},` +
			`{"under":"data/sub/","suffix":".json","command":["tool"]}]}`,
		"lists/empty.json": `{}`,
	})
	keyer := readsKeyer(test, repository, nil)
	files := keyer.tree.Paths()
	reads, whole := keyer.generatedReads("lists/valid.json", files)
	if whole {
		test.Fatal("generatedReads of a valid list is the whole tree")
	}
	// The path no tree holds isn't read, a sibling directory whose name starts with the under's isn't under it, and a
	// file under it is read whatever its suffix.
	readsExpectList(test, "the reads of a valid list", reads,
		[]string{"data/one.txt", "data/sub/a.json", "data/sub/b.txt", "lists/valid.json"})
	reads, whole = keyer.generatedReads("lists/empty.json", files)
	if whole {
		test.Fatal("generatedReads of a list naming no file is the whole tree")
	}
	readsExpectList(test, "the reads of a list naming no file", reads, []string{"lists/empty.json"})
}

func TestAGeneratedReadIsTheWholeTreeWhenItsListIsNotTheShapeTheReaderKnows(test *testing.T) {
	test.Parallel()
	rows := []struct {
		name    string
		content string
	}{
		{"not JSON", `{`},
		{"a second value after the first", `{"files":[]} {"files":[]}`},
		{"text after the first value", `{"files":[]} x`},
		{"a field the shape doesn't know", `{"files":[],"extra":1}`},
		{"a field an entry doesn't know", `{"files":[{"path":"data/one.txt","bogus":1}]}`},
		{"a field of the wrong type", `{"files":"data/one.txt"}`},
		{"an entry naming both a path and an under", `{"files":[{"path":"data/one.txt","under":"data/"}]}`},
		{"an entry naming neither", `{"files":[{"suffix":".txt"}]}`},
		{"an absolute path", `{"files":[{"path":"/data/one.txt"}]}`},
		{"a path above the tree", `{"files":[{"path":"../one.txt"}]}`},
		{"the parent as a path", `{"files":[{"path":".."}]}`},
		{"a path that isn't clean", `{"files":[{"path":"data/../data/one.txt"}]}`},
		{"a path that starts at dot", `{"files":[{"path":"./data/one.txt"}]}`},
		{"a path that ends in a slash", `{"files":[{"path":"data/"}]}`},
		{"an under with no slash at its end", `{"files":[{"under":"data/sub"}]}`},
		{"the root as an under", `{"files":[{"under":"./"}]}`},
		{"a slash as an under", `{"files":[{"under":"/"}]}`},
		{"an absolute under", `{"files":[{"under":"/data/"}]}`},
		{"an under above the tree", `{"files":[{"under":"../data/"}]}`},
		{"an under that isn't clean", `{"files":[{"under":"data//"}]}`},
		{"an under with a dot in it", `{"files":[{"under":"data/./sub/"}]}`},
		{"a valid entry before a bad one", `{"files":[{"path":"data/one.txt"},{"under":"data/sub"}]}`},
	}
	files := map[string]string{"data/one.txt": "one\n", "data/sub/a.json": "{}\n"}
	for index, row := range rows {
		files[fmt.Sprintf("lists/case%02d.json", index)] = row.content
	}
	repository := gate_fixture.NewRepository(test)
	repository.Commit(files)
	keyer := readsKeyer(test, repository, nil)
	tracked := keyer.tree.Paths()
	for index, row := range rows {
		list := fmt.Sprintf("lists/case%02d.json", index)
		if reads, whole := keyer.generatedReads(list, tracked); !whole {
			test.Errorf("%s (%s): generatedReads is %q, want the whole tree", row.name, list, reads)
		}
	}
}

func TestAListedPathIsALineOfItsListThatIsNeitherBlankNorAComment(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(map[string]string{
		"lists/reads.txt": "# the paths\n\n  data/one.txt  \r\ndata/two.txt\n#data/three.txt\n   \n\tdata/four.txt",
	})
	keyer := readsKeyer(test, repository, nil)
	got, listedError := keyer.listedPaths("lists/reads.txt")
	if listedError != nil {
		test.Fatal(listedError)
	}
	readsExpectList(test, "the listed paths", got, []string{"data/one.txt", "data/two.txt", "data/four.txt"})
}

func TestAListedPathsListThatIsNotThereNamesNoneAndOneThatCantBeReadIsAnError(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(map[string]string{"lists/reads.txt": "data/one.txt\n"})
	keyer := readsKeyer(test, repository, nil)
	got, missingError := keyer.listedPaths("lists/missing.txt")
	if missingError != nil || len(got) != 0 {
		test.Errorf("listedPaths of a missing list is %q, %v, want none and no error", got, missingError)
	}
	// A directory exists and can't be read as a list, which isn't the same as a list that isn't there.
	if got, directoryError := keyer.listedPaths("lists"); directoryError == nil {
		test.Errorf("listedPaths of a directory is %q and no error, want the read's error", got)
	}
}

func TestAReadsOfHoldsEachReadByItsPathAndIndexValueAndEachNameByItsNameAndMode(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(readsDeclaredFiles())
	keyer := readsWithExecutors(test, readsKeyer(test, repository, readsDeclaredPackages()),
		"reads a shared/one.txt\nreads a names/* paths\n", "")
	got, readsError := keyer.readsOf("a", nil, nil)
	if readsError != nil {
		test.Fatal(readsError)
	}
	// The pairs are in path order, a name among the reads by where its path falls, and a read is valued by its index
	// entry: git's mode and the blob id.
	want, hashError := pairsHash([][2]string{
		{"a/testdata/own.txt", "git 100644 " + repository.Git("rev-parse", "HEAD:a/testdata/own.txt")},
		{"names/x1.dat", "name 100644"},
		{"names/x2.dat", "name 100644"},
		{"shared/one.txt", "git 100644 " + repository.Git("rev-parse", "HEAD:shared/one.txt")},
	})
	if hashError != nil {
		test.Fatal(hashError)
	}
	if got != want {
		test.Errorf("readsOf(a) = %s, want %s", got, want)
	}
}

func TestAReadsOfMovesWithTheContentOfAReadAndNotWithAFileNoLineNames(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(readsDeclaredFiles())
	readsOfNow := func() string {
		test.Helper()
		keyer := readsWithExecutors(
			test,
			readsKeyer(test, repository, readsDeclaredPackages()),
			"reads a shared/one.txt\n",
			"",
		)
		reads, readsError := keyer.readsOf("a", nil, nil)
		if readsError != nil {
			test.Fatal(readsError)
		}
		return reads
	}
	before := readsOfNow()
	repository.Commit(map[string]string{"shared/two.log": "two moved\n", "b/testdata/b.txt": "b moved\n"})
	if unread := readsOfNow(); unread != before {
		test.Errorf("readsOf(a) moved to %s from %s when a file it doesn't read moved", unread, before)
	}
	repository.Commit(map[string]string{"shared/one.txt": "one moved\n"})
	if read := readsOfNow(); read == before {
		test.Errorf("readsOf(a) is %s before and after a file a line names changed its content", before)
	}
	afterRead := readsOfNow()
	repository.Commit(map[string]string{"a/testdata/own.txt": "own moved\n"})
	if own := readsOfNow(); own == afterRead {
		test.Errorf("readsOf(a) is %s before and after one of the package's own files changed its content", afterRead)
	}
}

func TestAReadsOfMovesForANamedPathOnlyWhenOneIsAddedOrRemoved(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(readsDeclaredFiles())
	readsOfNow := func() string {
		test.Helper()
		keyer := readsWithExecutors(
			test,
			readsKeyer(test, repository, readsDeclaredPackages()),
			"reads a names/* paths\n",
			"",
		)
		reads, readsError := keyer.readsOf("a", nil, nil)
		if readsError != nil {
			test.Fatal(readsError)
		}
		return reads
	}
	original := readsOfNow()
	repository.Commit(map[string]string{"names/x1.dat": "changed content\n"})
	contentChanged := readsOfNow()
	if contentChanged != original {
		test.Errorf("readsOf(a) moved to %s from %s when a named path's content changed", contentChanged, original)
	}
	repository.Commit(map[string]string{"names/x3.dat": "added\n"})
	added := readsOfNow()
	if added == contentChanged {
		test.Errorf("readsOf(a) is %s before and after a path a paths line matches was added", added)
	}
	repository.Commit(nil, "names/x2.dat")
	removed := readsOfNow()
	if removed == added {
		test.Errorf("readsOf(a) is %s before and after a path a paths line matches was removed", removed)
	}
}

// A listing says what kind each entry is, so a named file that turns into a link moves the key. Mutant: a name valued
// by its name alone.
func TestAReadsOfMovesForANamedFileThatTurnsIntoALink(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(readsDeclaredFiles())
	readsOfNow := func() string {
		test.Helper()
		keyer := readsWithExecutors(
			test,
			readsKeyer(test, repository, readsDeclaredPackages()),
			"reads a names/* paths\n",
			"",
		)
		reads, readsError := keyer.readsOf("a", nil, nil)
		if readsError != nil {
			test.Fatal(readsError)
		}
		return reads
	}
	file := readsOfNow()
	named := filepath.Join(repository.Root, "names", "x1.dat")
	if removeError := os.Remove(named); removeError != nil {
		test.Fatal(removeError)
	}
	if linkError := os.Symlink("x2.dat", named); linkError != nil {
		test.Fatal(linkError)
	}
	repository.Git("add", "names/x1.dat")
	repository.Git("commit", "--quiet", "--message", "x1 is a link")
	if link := readsOfNow(); link == file {
		test.Errorf("readsOf(a) is %s before and after a path a paths line names turned into a link", file)
	}
}

// A submodule a paths line matches is held at its commit, among the reads and not the names, since the names beneath
// it are its commit's to say. A listing inside it is then held by that commit; inside a submodule the unit doesn't
// hold, by nothing, whatever glob spells it. Mutants: a named submodule held by its name (its commit moves nothing),
// and a directory inside a submodule held by a glob.
func TestAPathsLineHoldsASubmoduleAtItsCommitAndNoGlobHoldsADirectoryInsideOne(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(wholeKeyFiles())
	first := "1111111111111111111111111111111111111111"
	readsPinGitlink(test, repository, "vendored/sub", first)
	keyNow := func(line string) Result {
		test.Helper()
		keyer := wholeKeyOpen(test, repository, Policy{CandidateExecutors: []byte("reads mid " + line + "\n")})
		result, keyError := keyer.Key(wholeKeyShared(), Unit{Package: wholeKeyModule + "/mid"})
		if keyError != nil {
			test.Fatal(keyError)
		}
		return result
	}
	lines := []string{"* paths", "vendored/* paths", "vendored/sub/deep/*", "vendored/sub/deep/* paths"}
	before := map[string]Result{}
	for _, line := range lines {
		before[line] = keyNow(line)
	}
	for _, line := range lines {
		result := before[line]
		held := !strings.HasPrefix(line, "vendored/sub/")
		if reads, rule := result.Declared.Reads("vendored/sub"); reads != held {
			test.Errorf("under %q the submodule is read %t (%s), want %t", line, reads, rule, held)
		}
		if slices.Contains(result.ReadNames, "vendored/sub") {
			test.Errorf("under %q the submodule is held by its name, which says nothing of its commit", line)
		}
		for _, directory := range []string{"vendored/sub", "vendored/sub/deep"} {
			if holds, rule := result.Sets.Holds(directory); holds != held {
				test.Errorf("under %q Sets.Holds(%q) is %t (%s), want %t", line, directory, holds, rule, held)
			}
		}
	}
	for _, directory := range []string{".", "shared/deep", "vendored"} {
		if holds, _ := before["* paths"].Sets.Holds(directory); !holds {
			test.Errorf("Sets.Holds(%q) is false under a paths line for every name", directory)
		}
	}
	readsPinGitlink(test, repository, "vendored/sub", "2222222222222222222222222222222222222222")
	for _, line := range lines {
		held := !strings.HasPrefix(line, "vendored/sub/")
		if moved := keyNow(line).Key != before[line].Key; moved != held {
			test.Errorf("under %q the key moved %t with the submodule's commit, want %t", line, moved, held)
		}
	}
}

func TestAReadsOfUnionsTheCompilersFilesWithTheDeclaredReads(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(readsDeclaredFiles())
	readsOfNow := func(compilerFiles ...string) string {
		test.Helper()
		keyer := readsWithExecutors(test, readsKeyer(test, repository, readsDeclaredPackages()), "", "")
		reads, readsError := keyer.readsOf("a", compilerFiles, nil)
		if readsError != nil {
			test.Fatal(readsError)
		}
		return reads
	}
	alone := readsOfNow()
	withCompiler := readsOfNow("shared/two.log")
	if withCompiler == alone {
		test.Errorf("readsOf(a) is %s with and without a compiler file", alone)
	}
	if again := readsOfNow("a/testdata/own.txt", "shared/two.log", "shared/two.log"); again != withCompiler {
		test.Errorf(
			"readsOf(a) with a compiler file listed twice, or one the package reads already, is %s, want %s",
			again,
			withCompiler,
		)
	}
	repository.Commit(map[string]string{"shared/two.log": "two moved\n"})
	if moved := readsOfNow("shared/two.log"); moved == withCompiler {
		test.Errorf("readsOf(a) is %s before and after a compiler file changed its content", moved)
	}
}

func TestAReadsOfReadsAGitlinkAtItsCommitAndNotItsFiles(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(map[string]string{
		"go.mod":             "module example.test/m\n\ngo 1.21\n",
		"a/a.go":             "package a\n",
		"a/a_test.go":        "package a\n",
		"a/testdata/own.txt": "own\n",
	})
	firstCommit := "1111111111111111111111111111111111111111"
	secondCommit := "2222222222222222222222222222222222222222"
	readsOfNow := func() string {
		test.Helper()
		keyer := readsWithExecutors(test, readsKeyer(test, repository, []*listedPackage{
			{
				ImportPath:  readsModule + "/a",
				Directory:   "a",
				GoFiles:     []string{"a.go"},
				TestGoFiles: []string{"a_test.go"},
			},
		}), "", "")
		reads, readsError := keyer.readsOf("a", nil, nil)
		if readsError != nil {
			test.Fatal(readsError)
		}
		return reads
	}
	readsPinGitlink(test, repository, "a/sub", firstCommit)
	got := readsOfNow()
	ownValue := "git 100644 " + repository.Git("rev-parse", "HEAD:a/testdata/own.txt")
	want, hashError := pairsHash([][2]string{{"a/sub", "gitlink " + firstCommit}, {"a/testdata/own.txt", ownValue}})
	if hashError != nil {
		test.Fatal(hashError)
	}
	if got != want {
		test.Errorf("readsOf(a) = %s, want %s, the submodule held at its pinned commit", got, want)
	}
	readsPinGitlink(test, repository, "a/sub", secondCommit)
	if moved := readsOfNow(); moved == got {
		test.Errorf("readsOf(a) is %s before and after its submodule's commit moved", got)
	}
}
