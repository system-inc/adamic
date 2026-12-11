package build_cache

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// The directories a module's go.mod and go.work replace modules with, as the recipe keys their go.mod and go.sum: a
// replaced module selects versions through its go.mod whether or not the binary links a package of it (#c2chyab).
// A versioned replacement names no directory. Mutant: the workspace's replacements left out.
func TestLocalReplacementsAreTheMainModulesAndTheWorkspaces(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	write(
		test,
		root,
		"go.mod",
		"module example.com/main\n\ngo 1.22\n\nreplace example.com/shim => ./shim\n\nreplace example.com/far => example.com/other v1.0.0\n",
	)
	write(test, root, "shim/go.mod", "module example.com/shim\n\ngo 1.22\n")
	write(test, root, "go.work", "go 1.22\n\nuse .\n\nreplace example.com/tool => ./tool\n")
	directories, localReplacementsError := localReplacements(root, root)
	if localReplacementsError != nil {
		test.Fatal(localReplacementsError)
	}
	want := []string{filepath.Join(root, "shim"), filepath.Join(root, "tool")}
	if !slices.Equal(directories, want) {
		test.Fatalf("replacements %q, want %q", directories, want)
	}
}

// A miss counts every differing entry by kind, the ones past the eighth it names included (Judge, #m5z9d6q): Loom's
// judge voids a miss as the box's only when every differing entry is a system file, so a tree file past the eighth
// must still show in the counts. Here eighteen system files differ, a tree file's content past the eighth, and a
// product last; one system file is unchanged.
func TestAMissCountsEveryDifferingEntryByKind(test *testing.T) {
	test.Parallel()
	var set readSet
	var values []string
	for index := range 21 {
		entry := readEntry{
			Kind:  "system",
			Path:  fmt.Sprintf("/usr/include/h%02d.h", index),
			Value: shortValue("recorded"),
		}
		switch index {
		case 15:
			entry.Kind, entry.Path = "content", "source/a.c"
		case 20:
			entry.Kind, entry.Path = "product", "0123abcd"
		}
		set.Entries = append(set.Entries, entry)
		values = append(values, "now")
	}
	values[3] = "recorded"
	got := changed(set, evaluation{key: "k", values: values})
	want := "20 of 21 entries it read differ from its newest traced build " +
		"(by kind: content 1, product 1, system 18): " +
		"system /usr/include/h00.h, system /usr/include/h01.h, system /usr/include/h02.h, system /usr/include/h04.h, " +
		"system /usr/include/h05.h, system /usr/include/h06.h, system /usr/include/h07.h, system /usr/include/h08.h, " +
		"and 12 more"
	if got != want {
		test.Fatalf("the miss reads\n%s\nwant\n%s", got, want)
	}
	// Eight or fewer are all named, with their counts still ahead of them.
	got = changed(readSet{Entries: set.Entries[14:17]}, evaluation{key: "k", values: values[14:17]})
	if want := "3 of 3 entries it read differ from its newest traced build (by kind: content 1, system 2): " +
		"system /usr/include/h14.h, content source/a.c, system /usr/include/h16.h"; got != want {
		test.Fatalf("the miss reads\n%s\nwant\n%s", got, want)
	}
}

// A dependency's ignored files stay in a recipe, since a build-constraint edit can compile one in, but not its ignored
// test files: another platform's _test.go is compiled into no binary but its own package's tests, which still key it.
// Mutants, each caught: a dependency's ignored test files kept; its other ignored files dropped; the package under
// test's ignored test files dropped.
// Not parallel: go list runs in the module.
func TestARecipeKeepsADependencysIgnoredFilesButNotItsIgnoredTests(test *testing.T) {
	root, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	other := "windows"
	if runtime.GOOS == "windows" {
		other = "linux"
	}
	for name, content := range map[string]string{
		"go.mod":                    "module example.com/ignored\n\ngo 1.22\n",
		"a/a.go":                    "package a\n\nfunc A() int { return 1 }\n",
		"a/a_" + other + ".go":      "package a\n\nfunc onOther() {}\n",
		"a/a_" + other + "_test.go": "package a\n",
		"a/a_test.go":               "package a\n",
		"cmd/b/main.go":             "package main\n\nimport \"example.com/ignored/a\"\n\nfunc main() { _ = a.A() }\n",
	} {
		write(test, root, name, content)
	}
	gitIn(test, root, "init", "-q")
	gitIn(test, root, "add", ".")
	gitIn(test, root, "commit", "-q", "-m", "module")
	forgetTracked()
	test.Setenv("GOWORK", "off")
	binary := recipeOf(root, journalEntry{Package: "example.com/ignored/cmd/b"})
	if binary.reason != "" {
		test.Fatal(binary.reason)
	}
	has := func(found recipe, path string) bool {
		return slices.Contains(found.entries, readEntry{Kind: "content", Path: path})
	}
	if !has(binary, "a/a_"+other+".go") || has(binary, "a/a_"+other+"_test.go") || has(binary, "a/a_test.go") {
		test.Fatalf(
			"cmd/b's recipe %+v: a's ignored file kept, its test files, ignored or not, left out",
			binary.entries,
		)
	}
	tests := recipeOf(root, journalEntry{Package: "example.com/ignored/a.test"})
	if tests.reason != "" || !has(tests, "a/a_"+other+"_test.go") || !has(tests, "a/a_test.go") {
		test.Fatalf("a's own tests' recipe %+v (%s) lacks its test files", tests.entries, tests.reason)
	}
}

// A recipe keys a linked package's directory by its non-test names (packageListingKind): a dependency's test file is
// compiled into no binary but its own package's tests (#c2chyab), so one added to a moves no key of cmd/b's, where
// go/internal/flow's new test file moved all 200 runtime archive keys on main 9ac2dc52, while a non-test .go file added
// there, ignored or not, still moves it. The package under test keeps every name, and so does a package with an embed
// pattern, which a new _test.go can match (Compiler's and Node's rulings). Mutants, each caught: the recipe's listing
// left whole for every package; the package listing valued as a whole one; the narrowing applied to every listing kind
// (the package under test's and the embedding package's listings then hold still); a package with an embed pattern
// narrowed; the package under test narrowed; a non-test .go file dropped by the narrowing too.
// Not parallel: go list runs in the module, and test.Setenv takes the trace and read modes away.
func TestARecipeListsADependencysDirectoryWithoutItsTestFiles(test *testing.T) {
	root, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	for name, content := range map[string]string{
		"go.mod":        "module example.com/listed\n\ngo 1.22\n",
		"a/a.go":        "package a\n\nfunc A() int { return 1 }\n",
		"a/a_test.go":   "package a\n",
		"e/e.go":        "package e\n\nimport \"embed\"\n\n//go:embed *.txt\nvar Data embed.FS\n",
		"e/data.txt":    "data\n",
		"cmd/b/main.go": "package main\n\nimport (\n\t\"example.com/listed/a\"\n\t\"example.com/listed/e\"\n)\n\nfunc main() { _, _ = a.A(), e.Data }\n",
	} {
		write(test, root, name, content)
	}
	gitIn(test, root, "init", "-q")
	gitIn(test, root, "add", ".")
	gitIn(test, root, "commit", "-q", "-m", "module")
	forgetTracked()
	test.Setenv("GOWORK", "off")
	// Each value read afresh: a trace or read mode holds what it values for the process's life (heldForLife).
	test.Setenv("ADAMIC_BUILD_TRACE", "")
	test.Setenv("ADAMIC_BUILD_CACHE", "")
	binary := recipeOf(root, journalEntry{Package: "example.com/listed/cmd/b"})
	tests := recipeOf(root, journalEntry{Package: "example.com/listed/a.test"})
	if binary.reason != "" || tests.reason != "" {
		test.Fatalf("cmd/b's recipe: %s; a's tests' recipe: %s", binary.reason, tests.reason)
	}
	dependency, embedding, under := readEntry{
		Kind: packageListingKind,
		Path: "a",
	}, readEntry{Kind: "listing", Path: "e"}, readEntry{Kind: "listing", Path: "a"}
	if !slices.Contains(binary.entries, dependency) || slices.Contains(binary.entries, under) {
		test.Errorf(
			"cmd/b's recipe keys its dependency a's directory as %+v, want %+v alone",
			binary.entries,
			dependency,
		)
	}
	if !slices.Contains(binary.entries, embedding) ||
		slices.Contains(binary.entries, readEntry{Kind: packageListingKind, Path: "e"}) {
		test.Errorf(
			"cmd/b's recipe keys e, whose go:embed can match a new file, as %+v, want %+v alone",
			binary.entries,
			embedding,
		)
	}
	if !slices.Contains(tests.entries, under) || slices.Contains(tests.entries, dependency) {
		test.Errorf("a's tests' recipe keys a's own directory as %+v, want %+v alone", tests.entries, under)
	}
	valued := func(entry readEntry) string {
		test.Helper()
		forgetTracked()
		value, treeEntryValueError := treeEntryValue(root, "", entry)
		if treeEntryValueError != nil {
			test.Fatalf("%s %s: %v", entry.Kind, entry.Path, treeEntryValueError)
		}
		return value
	}
	committed := func(name, content string) {
		test.Helper()
		write(test, root, name, content)
		gitIn(test, root, "add", name)
	}
	before := map[readEntry]string{dependency: valued(dependency), embedding: valued(embedding), under: valued(under)}
	committed("a/b_test.go", "package a\n")
	if now := valued(dependency); now != before[dependency] {
		test.Errorf(
			"a test file added to cmd/b's dependency a moved its package listing from %s to %s",
			before[dependency],
			now,
		)
	}
	if now := valued(under); now == before[under] {
		test.Errorf("a test file added to a left the listing a's own tests key at %s", now)
	}
	committed("e/e_test.go", "package e\n")
	if now := valued(embedding); now == before[embedding] {
		test.Errorf("a test file added to e, whose go:embed pattern can match one, left its listing at %s", now)
	}
	// Every Go source name but a _test.go one still counts: a non-test .go file, and one a build constraint leaves out.
	// A file go never compiles and a testdata directory count for nothing (TestADependencysMarkdownFileMovesNoKey,
	// TestADependencysSubdirectoryMovesNoKey).
	for name, content := range map[string]string{
		"a/b.go":       "package a\n",
		"a/b_never.go": "//go:build never\n\npackage a\n",
	} {
		previous := valued(dependency)
		committed(name, content)
		if now := valued(dependency); now == previous {
			test.Errorf("%s added to cmd/b's dependency a left its package listing at %s", name, now)
		}
	}
}

// A directory a build's own code listed, read by a traced readdir, is keyed by every name it holds, its test files
// included: only the recipe's package listing leaves them out (packageListingKind). Mutant: the narrowing applied to
// every listing kind, so a test file added where the build listed is a hit.
// Not parallel: newRig.
func TestATracedListingCountsTestFiles(test *testing.T) {
	rig := newRig(test)
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	rig.window(build.Build, func() { rig.list(rig.pid, "source") })
	if settlement := rig.settle(test); len(settlement.Settled) != 1 || len(settlement.Refused) != 0 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	if entries := rig.entries(test, build.NameKey); !slices.Contains(entries, "listing source") {
		test.Fatalf("the read set %q doesn't list source", entries)
	}
	product, readingError := reading(test, port)
	if readingError != nil {
		test.Fatalf("the tree it settled on missed: %v", readingError)
	}
	write(test, rig.root, "source/c_test.go", "package source\n")
	gitIn(test, rig.root, "add", "source/c_test.go")
	forgetTracked()
	if found, readingError := reading(
		test,
		port,
	); !errors.Is(readingError, ErrorNotBuilt) || !strings.Contains(readingError.Error(), "listing source") {
		test.Fatalf(
			"a test file added where the build listed found %q (settled %s), %v; want a miss naming listing source",
			found,
			product,
			readingError,
		)
	}
}

// listedRecipe is the recipe of pkg's binary in a module of its own, files committed at a temporary root, and the root.
// Each tree value is read afresh: a trace or read mode holds what it values for the process's life (heldForLife). Its
// callers aren't parallel: go list runs in the module, and test.Setenv takes the trace and read modes away.
func listedRecipe(test *testing.T, files map[string]string, packagePath string) (string, recipe) {
	test.Helper()
	root, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	for name, content := range files {
		write(test, root, name, content)
	}
	gitIn(test, root, "init", "-q")
	gitIn(test, root, "add", ".")
	gitIn(test, root, "commit", "-q", "-m", "module")
	forgetTracked()
	test.Setenv("GOWORK", "off")
	test.Setenv("ADAMIC_BUILD_TRACE", "")
	test.Setenv("ADAMIC_BUILD_CACHE", "")
	found := recipeOf(root, journalEntry{Package: packagePath})
	if found.reason != "" {
		test.Fatalf("%s's recipe: %s", packagePath, found.reason)
	}
	return root, found
}

// listingMoves says whether adding name, tracked, to the tree at root moves entry's value, and with it the key of every
// product whose read set holds it: a read set isn't recomputed on a later tree, so the entry is all that can see it.
func listingMoves(test *testing.T, root string, entry readEntry, name, content string) bool {
	test.Helper()
	valued := func() string {
		test.Helper()
		forgetTracked()
		value, treeEntryValueError := treeEntryValue(root, "", entry)
		if treeEntryValueError != nil {
			test.Fatalf("%s %s: %v", entry.Kind, entry.Path, treeEntryValueError)
		}
		return value
	}
	before := valued()
	write(test, root, name, content)
	gitIn(test, root, "add", name)
	return valued() != before
}

// listedModuleFiles is a module whose cmd/b links a, a plain package, and e, one with an embed pattern.
var listedModuleFiles = map[string]string{
	"go.mod":        "module example.com/listed\n\ngo 1.22\n",
	"a/a.go":        "package a\n\nfunc A() int { return 1 }\n",
	"e/e.go":        "package e\n\nimport \"embed\"\n\n//go:embed *.txt\nvar Data embed.FS\n",
	"e/data.txt":    "data\n",
	"cmd/b/main.go": "package main\n\nimport (\n\t\"example.com/listed/a\"\n\t\"example.com/listed/e\"\n)\n\nfunc main() { _, _ = a.A(), e.Data }\n",
}

// A markdown file added to a linked package's directory moves no key of a binary linking it: go/build never takes a .md
// into a package, yet adding go/internal/flow/generator_trace.mutants.md moved all 181 runtime archive keys, their
// bytes equal (fix 1b). Nor does a name whose extension is a source one in another case only (.C), since go/build
// matches extensions case-sensitively. Mutants, each caught: the package listing naming every non-test name again (fix
// 1's); packageSourceExtensions matched without regard to case.
// Not parallel: listedRecipe.
func TestADependencysMarkdownFileMovesNoKey(test *testing.T) {
	root, binary := listedRecipe(test, listedModuleFiles, "example.com/listed/cmd/b")
	dependency := readEntry{Kind: packageListingKind, Path: "a"}
	if !slices.Contains(binary.entries, dependency) {
		test.Fatalf("cmd/b's recipe %+v lacks %+v", binary.entries, dependency)
	}
	for name, content := range map[string]string{"a/notes.md": "# Notes\n", "a/shout.C": "int shout;\n"} {
		if listingMoves(test, root, dependency, name, content) {
			test.Errorf("%s added to cmd/b's dependency a moved its package listing", name)
		}
	}
}

// Every Go source file added to a linked package's directory still moves the key of a binary linking it, by its
// extension alone: a non-test .go file, a C file (go/build's CFiles), and a .go file a build constraint leaves out,
// which an edit of the constraint compiles in without moving any other entry. So does a go.mod, which makes the
// directory a module of its own, so go list would load another package there. Mutants, each caught: .go dropped from
// packageSourceExtensions; .c dropped from it; the package listing filtered by what the build context matches
// (go/build's own MatchFile) instead of by extension, which drops the ignored file; go.mod dropped from packageSource.
// Not parallel: listedRecipe.
func TestADependencysGoSourceFilesMoveItsKey(test *testing.T) {
	root, binary := listedRecipe(test, listedModuleFiles, "example.com/listed/cmd/b")
	dependency := readEntry{Kind: packageListingKind, Path: "a"}
	if !slices.Contains(binary.entries, dependency) {
		test.Fatalf("cmd/b's recipe %+v lacks %+v", binary.entries, dependency)
	}
	for _, added := range []struct{ name, content string }{
		{"a/b.go", "package a\n"},
		{"a/c.c", "int c;\n"},
		{"a/ignored.go", "//go:build ignore\n\npackage a\n"},
		{"a/go.mod", "module example.com/separate\n\ngo 1.22\n"},
	} {
		if !listingMoves(test, root, dependency, added.name, added.content) {
			test.Errorf("%s added to cmd/b's dependency a left its package listing as it was", added.name)
		}
	}
}

// A markdown file added to a linked package with an embed pattern still moves the key of a binary linking it: a pattern
// can match any name, so the package keeps its whole listing, though *.txt matches no .md. Mutants, each caught: the
// embed pattern's exception dropped from recipeEntries (e narrowed); the narrowing applied to every listing kind.
// Not parallel: listedRecipe.
func TestAnEmbeddingDependencysMarkdownFileMovesItsKey(test *testing.T) {
	root, binary := listedRecipe(test, listedModuleFiles, "example.com/listed/cmd/b")
	embedding := readEntry{Kind: "listing", Path: "e"}
	if !slices.Contains(binary.entries, embedding) ||
		slices.Contains(binary.entries, readEntry{Kind: packageListingKind, Path: "e"}) {
		test.Fatalf(
			"cmd/b's recipe keys e, whose go:embed can match a new file, as %+v, want %+v alone",
			binary.entries,
			embedding,
		)
	}
	if !listingMoves(test, root, embedding, "e/notes.md", "# Notes\n") {
		test.Error(
			"a markdown file added to e, whose go:embed pattern can match a new name, left its listing as it was",
		)
	}
}

// A markdown file added to the package under test's directory still moves its own test binary's key: its listing is
// the whole one, every name counted. Mutants, each caught: the package under test narrowed in recipeEntries; the
// narrowing applied to every listing kind.
// Not parallel: listedRecipe.
func TestThePackageUnderTestsMarkdownFileMovesItsKey(test *testing.T) {
	root, tests := listedRecipe(test, listedModuleFiles, "example.com/listed/a.test")
	under := readEntry{Kind: "listing", Path: "a"}
	if !slices.Contains(tests.entries, under) ||
		slices.Contains(tests.entries, readEntry{Kind: packageListingKind, Path: "a"}) {
		test.Fatalf("a's tests' recipe keys a's own directory as %+v, want %+v alone", tests.entries, under)
	}
	if !listingMoves(test, root, under, "a/notes.md", "# Notes\n") {
		test.Error("a markdown file added to a left the listing a's own tests key as it was")
	}
}

// A subdirectory added to a linked package's directory moves no key of a binary linking it, whatever it holds: a
// testdata directory, a directory of notes, or another package, which a binary links only once a .go file it compiles
// imports it, an edit keyed by content. Mutant: the package listing naming its subdirectories, with their trailing "/",
// again.
// Not parallel: listedRecipe.
func TestADependencysSubdirectoryMovesNoKey(test *testing.T) {
	root, binary := listedRecipe(test, listedModuleFiles, "example.com/listed/cmd/b")
	dependency := readEntry{Kind: packageListingKind, Path: "a"}
	if !slices.Contains(binary.entries, dependency) {
		test.Fatalf("cmd/b's recipe %+v lacks %+v", binary.entries, dependency)
	}
	for name, content := range map[string]string{
		"a/testdata/input.txt": "input\n",
		"a/docs/guide.md":      "# Guide\n",
		"a/nested/nested.go":   "package nested\n",
	} {
		if listingMoves(test, root, dependency, name, content) {
			test.Errorf("%s added to cmd/b's dependency a moved its package listing", name)
		}
	}
}

// A linked cgo package whose include path reaches into its own directory (`#cgo CFLAGS: -I${SRCDIR}/sub`) keeps its
// whole listing, so a header added under sub/ moves the key of a binary linking it: a header the include path reaches
// there can change what compiles, and the narrowed listing names no subdirectory. A package whose include path reaches
// only outside its directory stays narrowed. Every include-path option counts, not only -I: s's
// `-isystem ${SRCDIR}/sub`, the option and its path in two words, keeps s whole too. It needs go list to report the cgo
// flags, which it does only with cgo on, and skips, saying so, where no C compiler leaves cgo off. Mutants, each
// caught: the cgo include exception dropped from recipeEntries (c narrowed); any -I flag taken as reaching into the
// package (o kept whole); a flag read only as "-I" with its path in the next word (c narrowed); only -I read (s
// narrowed); CgoCFLAGS left undecoded (c narrowed).
// Not parallel: listedRecipe.
func TestACgoDependencysIncludedSubdirectoryMovesItsKey(test *testing.T) {
	files := map[string]string{
		"go.mod":            "module example.com/listed\n\ngo 1.22\n",
		"c/c.go":            "package c\n\n// #cgo CFLAGS: -I${SRCDIR}/sub\n// static int answer(void) { return 42; }\nimport \"C\"\n\nfunc Answer() int { return int(C.answer()) }\n",
		"o/o.go":            "package o\n\n// #cgo CFLAGS: -I${SRCDIR}/../include\n// static int other(void) { return 7; }\nimport \"C\"\n\nfunc Other() int { return int(C.other()) }\n",
		"s/s.go":            "package s\n\n// #cgo CFLAGS: -isystem ${SRCDIR}/sub\n// static int searched(void) { return 3; }\nimport \"C\"\n\nfunc Searched() int { return int(C.searched()) }\n",
		"include/outside.h": "#define OUTSIDE 1\n",
		"cmd/b/main.go":     "package main\n\nimport (\n\t\"example.com/listed/c\"\n\t\"example.com/listed/o\"\n\t\"example.com/listed/s\"\n)\n\nfunc main() { _, _, _ = c.Answer(), o.Other(), s.Searched() }\n",
	}
	root, binary := listedRecipe(test, files, "example.com/listed/cmd/b")
	command := toolchain.Command("go", "list", "-f", "{{.CgoCFLAGS}}", "example.com/listed/c")
	command.Dir = root
	flags, outputError := command.Output()
	if outputError != nil {
		test.Fatalf("go list of c's cgo flags: %v", outputError)
	}
	if !strings.Contains(string(flags), "-I") {
		test.Skipf(
			"go list reports no cgo flags for c (%s), so cgo is off here, as it is without a C compiler: the include exception has nothing to read",
			strings.TrimSpace(string(flags)),
		)
	}
	including := readEntry{Kind: "listing", Path: "c"}
	if !slices.Contains(binary.entries, including) ||
		slices.Contains(binary.entries, readEntry{Kind: packageListingKind, Path: "c"}) {
		test.Fatalf(
			"cmd/b's recipe keys c, whose cgo include path reaches c/sub, as %+v, want %+v alone",
			binary.entries,
			including,
		)
	}
	if outside := (readEntry{Kind: packageListingKind, Path: "o"}); !slices.Contains(binary.entries, outside) {
		test.Errorf(
			"cmd/b's recipe keys o, whose cgo include path reaches only outside it, as %+v, want %+v",
			binary.entries,
			outside,
		)
	}
	if !listingMoves(test, root, including, "c/sub/answer.h", "#define ANSWER 42\n") {
		test.Error("a header added under c/sub, which c's include path reaches, left c's listing as it was")
	}
	system := readEntry{Kind: "listing", Path: "s"}
	if !slices.Contains(binary.entries, system) ||
		slices.Contains(binary.entries, readEntry{Kind: packageListingKind, Path: "s"}) {
		test.Fatalf(
			"cmd/b's recipe keys s, whose -isystem include path reaches s/sub, as %+v, want %+v alone",
			binary.entries,
			system,
		)
	}
	if !listingMoves(test, root, system, "s/sub/system.h", "#define SYSTEM 3\n") {
		test.Error("a header added under s/sub, which s's -isystem include path reaches, left s's listing as it was")
	}
}

// TypeScript's JavaScript sys asks whether the file system is case-sensitive by looking for its own __filename with
// every letter's case swapped: a file node read, not a program it ran (#4gp2ytz, Compiler's find in
// adamic/language/api's typescript.js). That lookup is the file system's case, never an absolute path naming the
// checkout, so one tree at two checkout paths keys alike. Mutant that fails it: caseProbe asking only of programs run,
// so the swapped path is keyed absolute.
// Not parallel: newRig.
func TestACaseProbeOfAFileTheRunReadIsTheFileSystemsCase(test *testing.T) {
	rig := newRig(test)
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	read := filepath.Join(rig.root, "source/a.c")
	rig.window(build.Build, func() {
		rig.open(rig.pid, "source/a.c")
		rig.missing(rig.pid, swapCase(read))
	})
	if settlement := rig.settle(test); len(settlement.Settled) != 1 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	entries := rig.entries(test, build.NameKey)
	if !slices.Contains(entries, "filesystem case") ||
		slices.ContainsFunc(entries, func(entry string) bool { return strings.HasPrefix(entry, "absolute ") }) {
		test.Fatalf("entries %q: want the file system's case, and no absolute path naming the checkout", entries)
	}
}
