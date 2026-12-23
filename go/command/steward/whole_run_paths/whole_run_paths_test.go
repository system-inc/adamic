package whole_run_paths

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	stewardPath = "go/command/steward"
	sandboxPath = "go/setup/sandboxed-job.sh"
	module      = "github.com/system-inc/adamic"
)

// root is the tree's, from this package's directory.
var root = filepath.Join("..", "..", "..", "..")

// moduleFiles say which modules, at which versions, go builds steward and every test with.
var moduleFiles = []string{"go.mod", "go.sum", "go.work", "go.work.sum", ".gitmodules"}

// read is the text of the file at relative, from root.
func read(test *testing.T, relative string) string {
	test.Helper()
	contents, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(relative)))
	if readError != nil {
		test.Fatal(readError)
	}
	return string(contents)
}

// listed is what ListPath lists, as every key reads it (Listed).
func listed(test *testing.T) List {
	test.Helper()
	list, listError := Listed([]byte(read(test, ListPath)))
	if listError != nil {
		test.Fatalf("%v, and a merge would skip on a changed steward's word", listError)
	}
	return list
}

// covers says entries hold place, a file, a folder or a submodule from the root, as Loom reads them: one that ends in a
// slash is a folder and all below it, and any other is exactly that path.
func covers(entries []string, place string) bool {
	return slices.ContainsFunc(entries, func(entry string) bool {
		return entry == place || strings.HasSuffix(entry, "/") && strings.HasPrefix(place+"/", entry)
	})
}

// submodules are .gitmodules' paths.
func submodules(test *testing.T) []string {
	test.Helper()
	var paths []string
	spelled := regexp.MustCompile(`(?m)^\s*path = (.+)$`)
	for _, found := range spelled.FindAllStringSubmatch(read(test, ".gitmodules"), -1) {
		paths = append(paths, found[1])
	}
	return paths
}

// importsOf are the packages the package at directory imports, its tests' left out and every platform's files read,
// since steward may be built on any.
func importsOf(test *testing.T, directory string) []string {
	test.Helper()
	entries, readError := os.ReadDir(filepath.Join(root, filepath.FromSlash(directory)))
	if readError != nil {
		test.Fatal(readError)
	}
	imported := map[string]bool{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		at := filepath.Join(root, filepath.FromSlash(directory), entry.Name())
		file, parseError := parser.ParseFile(token.NewFileSet(), at, nil, parser.ImportsOnly)
		if parseError != nil {
			test.Fatal(parseError)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			if spec, isImport := node.(*ast.ImportSpec); isImport {
				if from, unquoteError := strconv.Unquote(spec.Path.Value); unquoteError == nil {
					imported[from] = true
				}
			}
			return true
		})
	}
	return slices.Sorted(maps.Keys(imported))
}

// linked are the places in the tree go links into the program or package at start, itself among them, each with the
// package that brought it in: this module's packages by their folders, and a package of a module go.mod replaces with a
// folder of the tree by that folder. A module from outside the tree is go.sum's to hold.
func linked(test *testing.T, start string) map[string]string {
	test.Helper()
	replaced := map[string]string{}
	spelled := regexp.MustCompile(`(?m)^\s*(\S+) => \./(\S+)$`)
	for _, found := range spelled.FindAllStringSubmatch(read(test, "go.mod"), -1) {
		replaced[found[1]] = found[2]
	}
	places := map[string]string{start: start}
	for waiting := []string{start}; len(waiting) > 0; waiting = waiting[1:] {
		for _, imported := range importsOf(test, waiting[0]) {
			place, isOurs := strings.CutPrefix(imported, module+"/")
			if !isOurs {
				place = replacedPlace(replaced, imported)
			}
			if place == "" || places[place] != "" {
				continue
			}
			places[place] = waiting[0]
			if isOurs {
				waiting = append(waiting, place)
			}
		}
	}
	return places
}

// replacedPlace is where in the tree the package imported is, by the longest of replaced's modules that holds it, ""
// when none does.
func replacedPlace(replaced map[string]string, imported string) string {
	for from := imported; from != "." && from != "/"; from = path.Dir(from) {
		if place := replaced[from]; place != "" {
			return path.Join(place, strings.TrimPrefix(strings.TrimPrefix(imported, from), "/"))
		}
	}
	return ""
}

// scriptNames are the files of the tree the sandbox script names outside its comments, and those beside it, which it
// sources by its own folder.
func scriptNames(test *testing.T) []string {
	test.Helper()
	names := map[string]bool{sandboxPath: true}
	spelled := regexp.MustCompile(`(?:^|[^\w./-])(go/[\w./-]+\.\w+)|/([\w-]+\.sh)\b`)
	for _, line := range strings.Split(read(test, sandboxPath), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		for _, found := range spelled.FindAllStringSubmatch(line, -1) {
			name := found[1]
			if name == "" {
				name = path.Join(path.Dir(sandboxPath), found[2])
			}
			if _, statError := os.Stat(filepath.Join(root, filepath.FromSlash(name))); statError == nil {
				names[name] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(names))
}

// Every place that decides which tests a merge may skip is on the list, and every entry of the list names something, in
// a form Loom reads. Mutants: a package no entry covers linked into steward; an entry taken off the list; one that
// names nothing added; the script the sandbox sources left off.
func TestEveryChangeToWhatDecidesASkipRunsEveryTest(test *testing.T) {
	test.Parallel()
	// Reads: *.go
	// Reads: steward/Verify.jsonc
	// Reads: go.mod
	// Reads: .gitmodules
	// Reads: go/setup/*.sh
	// Reads paths: *
	list, held := listed(test), submodules(test)
	entries := list.Paths
	for place, by := range linked(test, stewardPath) {
		// A folder of a submodule changes only as the submodule's commit does.
		for _, submodule := range held {
			if strings.HasPrefix(place, submodule+"/") {
				place = submodule
			}
		}
		if !covers(entries, place) {
			test.Errorf("go links %s into steward, through %s, and no entry of %s's wholeRunPaths covers it: a change "+
				"to it could decide which tests run, so add it", place, by, ListPath)
		}
	}
	for _, place := range slices.Concat(scriptNames(test), moduleFiles) {
		if !list.Holds(place) {
			test.Errorf("%s decides what the tests run with, and %s doesn't hold it: list it, and let neverJudge "+
				"leave it alone", place, ListPath)
		}
	}
	for index, entry := range entries {
		trimmed := strings.TrimSuffix(entry, "/")
		if entry == "" || path.IsAbs(entry) || path.Clean(entry) != trimmed || strings.HasPrefix(entry, "..") ||
			strings.ContainsAny(entry, `*?[\`) {
			test.Errorf("the entry %q isn't a path from the root with forward slashes, no pattern and no ..", entry)
			continue
		}
		information, statError := os.Stat(filepath.Join(root, filepath.FromSlash(trimmed)))
		if statError != nil || information.IsDir() != (strings.HasSuffix(entry, "/") || slices.Contains(held, entry)) {
			test.Errorf("the entry %q names nothing: a folder ends in a slash, and a file or a submodule doesn't (%v)",
				entry, statError)
		}
		if slices.Contains(entries[:index], entry) {
			test.Errorf("the entry %q is there twice", entry)
		}
	}
}
