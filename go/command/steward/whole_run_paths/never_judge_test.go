package whole_run_paths

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// judgePath is the package that decides which passes a merge reuses, with all it links.
const judgePath = stewardPath + "/whole_suite"

// namedSafely are the words what judges a pass holds that neverJudge would leave a file out by, and the constants and
// variables whose text holds such a word wherever they're used, each by its file, with how often it's there and why no
// edit to a file so named changes a verdict of a package whose key doesn't hold it. A person has read each. One more
// use of either, or one in another file, is red until someone has read that too.
var namedSafely = map[string]struct {
	times int
	why   string
}{
	"go/command/steward/records/policy.go go/internal/regexp/testdata/generate-runtime-properties.py": {
		times: 1,
		why:   "the words of a generated file's first line, compared and never opened",
	},
	"go/command/steward/renames/renames.go _test.go": {
		times: 3,
		why:   "tells a test's name from another's among the paths a change renames",
	},
	"go/command/steward/unit_key/listed_package.go _test.go": {
		times: 2,
		why:   "parts a package's own tests, which its key holds, from its other files",
	},
	"go/command/steward/unit_key/product_tests.go _test.go": {
		times: 1,
		why:   "asks only whether the tree holds a product test at all, and refuses to key a tree whose policy is gone",
	},
	"go/command/steward/unit_key/product_tests.go testdata": {
		times: 1,
		why:   "passes over what go passes over",
	},
	"go/command/steward/unit_key/build_floor/closure_directory.go _test.go": {
		times: 1,
		why:   "leaves a dependency's tests out of what a package builds",
	},
	"go/command/steward/unit_key/build_floor/unit_judge.go _test.go": {
		times: 1,
		why:   "reads a test only for the package whose own it is, and its key holds it",
	},
	"go/compiler/build_cache/go_request.go _test.go": {
		times: 1,
		why:   "tells a test among the files of a build it was asked for",
	},
	"go/compiler/build_cache/reads.go _test.go": {
		times: 1,
		why:   "leaves tests out of what a product is built from",
	},
	"go/compiler/build_cache/settle.go _test.go": {
		times: 2,
		why:   "leaves tests out of what a product is built from",
	},
	"go/internal/reads_lines/classifier.go _test.go": {
		times: 1,
		why:   "makes executors.txt's lines, which Plan does in every merge",
	},
	"go/internal/reads_lines/reference_graph.go _test.go": {
		times: 2,
		why:   "makes executors.txt's lines, which Plan does in every merge",
	},
	"go/internal/reads_lines/package_directories.go testdata": {
		times: 1,
		why:   "passes over what go passes over",
	},
	"go/internal/reads_lines/reads_lines.go testdata": {
		times: 3,
		why:   "passes over what go passes over",
	},
	"go/internal/reads_lines/reads_lines.go go/command/steward/policy/executors.txt": {
		times: 1,
		why:   "each key holds its package's lines of it, the base's and the change's (whole_suite's policyOf)",
	},
	"go/command/steward/audit_reads/keyed_tree.go ExecutorsPath": {
		times: 1,
		why:   "holds a finished run's reads to the keys, and changes no verdict",
	},
	"go/command/steward/gate/executors/policy.go ExecutorsPath": {
		times: 2,
		why:   "names the file in an error's words",
	},
	"go/command/steward/records/policy.go regexpTablesGenerator": {
		times: 1,
		why:   "the words of a generated file's first line, compared and never opened",
	},
	"go/command/steward/unit_key/keyer.go ExecutorsPath": {
		times: 2,
		why:   "names the file in an error's words, over lines it was handed",
	},
	"go/command/steward/unit_key/own_policy.go ExecutorsPath": {
		times: 1,
		why:   "keys a tree to compare it with none, and makes no pass",
	},
	"go/command/steward/whole_suite/verdict_plan.go ExecutorsPath": {
		times: 1,
		why:   "each key holds its package's lines of it, the base's and the change's, and this is what reads them",
	},
	"go/internal/reads_lines/reads_lines.go ExecutorsPath": {
		times: 1,
		why:   "makes the file's lines from the comments, which Plan does in every merge",
	},
}

// sources are the Go files of the package at directory, its tests left out and every platform's read, each parsed with
// its comments, by its path from the root.
func sources(test *testing.T, directory string) map[string]*ast.File {
	test.Helper()
	entries, readError := os.ReadDir(filepath.Join(root, filepath.FromSlash(directory)))
	if readError != nil {
		test.Fatal(readError)
	}
	files := map[string]*ast.File{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		place := path.Join(directory, entry.Name())
		file, parseError := parser.ParseFile(token.NewFileSet(), filepath.Join(root, filepath.FromSlash(place)), nil,
			parser.ParseComments)
		if parseError != nil {
			test.Fatal(parseError)
		}
		files[place] = file
	}
	return files
}

// embedded are the files the `go:embed` lines of file, in the package at directory, name, a folder's all below it.
func embedded(test *testing.T, directory string, file *ast.File) []string {
	test.Helper()
	var places []string
	for _, group := range file.Comments {
		for _, comment := range group.List {
			patterns, isEmbed := strings.CutPrefix(comment.Text, "//go:embed ")
			if !isEmbed {
				continue
			}
			for pattern := range strings.FieldsSeq(patterns) {
				from := filepath.Join(root, filepath.FromSlash(directory))
				matches, globError := filepath.Glob(filepath.Join(from, strings.TrimPrefix(pattern, "all:")))
				if globError != nil || len(matches) == 0 {
					test.Fatalf("%s embeds %q, which names no file this test can find (%v)", directory, pattern,
						globError)
				}
				for _, match := range matches {
					places = append(places, filesBelow(test, match)...)
				}
			}
		}
	}
	return places
}

// filesBelow are the files at or below the path at, by their paths from the root.
func filesBelow(test *testing.T, at string) []string {
	test.Helper()
	var places []string
	walkError := filepath.WalkDir(at, func(name string, entry fs.DirEntry, entryError error) error {
		if entryError != nil || entry.IsDir() {
			return entryError
		}
		relative, relativeError := filepath.Rel(root, name)
		places = append(places, filepath.ToSlash(relative))
		return relativeError
	})
	if walkError != nil {
		test.Fatal(walkError)
	}
	return places
}

// leftOutBy says a file at a path that ends in word, or lies in a folder it names, may be one of never's: a part of it
// is a folder's name there, its last part has one of the endings, or it is the name of one of the files.
func leftOutBy(never NeverJudge, word string) bool {
	name := path.Base(word)
	return slices.ContainsFunc(strings.Split(word, "/"), func(part string) bool {
		return slices.Contains(never.Folders, part)
	}) || slices.ContainsFunc(never.Endings, func(ending string) bool {
		return strings.HasSuffix(name, ending)
	}) || slices.ContainsFunc(never.Files, func(file string) bool { return path.Base(file) == name })
}

// namesOfWords are the names of file's package-level constants and variables whose value holds a word never would leave
// a file out by, so a use of one names that file as the word itself does.
func namesOfWords(test *testing.T, file *ast.File, never NeverJudge) []*ast.Ident {
	test.Helper()
	var names []*ast.Ident
	for _, declaration := range file.Decls {
		general, isGeneral := declaration.(*ast.GenDecl)
		if !isGeneral {
			continue
		}
		for _, each := range general.Specs {
			spec, isValue := each.(*ast.ValueSpec)
			if !isValue {
				continue
			}
			for _, value := range spec.Values {
				if slices.ContainsFunc(words(test, value), func(word string) bool { return leftOutBy(never, word) }) {
					names = append(names, spec.Names...)
					break
				}
			}
		}
	}
	return names
}

// words are the words of the texts in at that could be a path or part of one, its imports' left out.
func words(test *testing.T, at ast.Node) []string {
	test.Helper()
	var found []string
	ast.Inspect(at, func(node ast.Node) bool {
		if _, isImport := node.(*ast.ImportSpec); isImport {
			return false
		}
		literal, isLiteral := node.(*ast.BasicLit)
		if !isLiteral || literal.Kind != token.STRING {
			return true
		}
		text, unquoteError := strconv.Unquote(literal.Value)
		if unquoteError != nil {
			test.Fatal(unquoteError)
		}
		for _, word := range strings.FieldsFunc(text, func(character rune) bool {
			return !strings.ContainsRune("./_-*", character) && (character < '0' || character > '9') &&
				(character < 'a' || character > 'z') && (character < 'A' || character > 'Z')
		}) {
			found = append(found, strings.TrimRight(word, "."))
		}
		return true
	})
	return found
}

// Nothing neverJudge leaves out judges: no file go compiles or embeds into steward is one, the files the sandbox script
// names aren't (TestEveryChangeToWhatDecidesASkipRunsEveryTest), and what decides a pass names no such file, in words
// or by a constant that holds them, but for the uses a person has read (namedSafely). An ending or a folder's name
// reaches files nobody has written yet, so this holds each change and not only today's. It can't see a path put
// together from parts none of which is such a name. No listed file is a link, since a key would hold where it leads and
// not what it leads to. And every entry leaves something out. Mutants: baseline.json, which steward embeds, left out;
// every .json left out; a file of a testdata folder opened by whole_suite; an entry that names nothing; a link into a
// testdata folder that go compiles; one more use of the constant that names executors.txt.
func TestWhatNeverJudgesIsNoPartOfAJudge(test *testing.T) {
	test.Parallel()
	// Reads: *.go
	// Reads: steward/Verify.jsonc
	// Reads: go.mod
	// Reads paths: *
	list := listed(test)
	held := submodules(test)
	inSubmodule := func(place string) bool {
		return slices.ContainsFunc(held, func(submodule string) bool { return strings.HasPrefix(place, submodule+"/") })
	}
	for directory := range linked(test, stewardPath) {
		if inSubmodule(directory) {
			continue
		}
		for place, file := range sources(test, directory) {
			for _, built := range append(embedded(test, directory, file), place) {
				if !list.Holds(built) {
					test.Errorf("go builds %s into steward, and %s leaves it out of what judges", built, ListPath)
				}
			}
		}
	}
	found := map[string]int{}
	judges := map[string]*ast.File{stewardPath + "/main.go": sources(test, stewardPath)[stewardPath+"/main.go"]}
	for directory := range linked(test, judgePath) {
		if !inSubmodule(directory) {
			maps.Copy(judges, sources(test, directory))
		}
	}
	named := map[string]bool{}
	for place, file := range judges {
		for _, word := range words(test, file) {
			if leftOutBy(list.NeverJudge, word) {
				found[place+" "+word]++
			}
		}
		for _, name := range namesOfWords(test, file, list.NeverJudge) {
			named[name.Name] = true
		}
	}
	for place, file := range judges {
		declared := namesOfWords(test, file, list.NeverJudge)
		ast.Inspect(file, func(node ast.Node) bool {
			if name, isName := node.(*ast.Ident); isName && named[name.Name] && !slices.Contains(declared, name) {
				found[place+" "+name.Name]++
			}
			return true
		})
	}
	for _, use := range slices.Sorted(maps.Keys(found)) {
		if safe := namedSafely[use]; safe.times != found[use] {
			test.Errorf("what judges a pass names what neverJudge leaves out %d times where namedSafely has %d: %s. "+
				"If it opens such a file, an edit to that file moves no key. Read it, and say in namedSafely why "+
				"it's safe, or leave less out", found[use], safe.times, use)
		}
	}
	for use, safe := range namedSafely {
		if found[use] == 0 || strings.TrimSpace(safe.why) == "" {
			test.Errorf("namedSafely has %q, which is there no more or says no why: take it off", use)
		}
	}
	for _, link := range linksBelow(test, list) {
		test.Errorf("%s is a link, and a key holds where it leads and not what is there, which neverJudge may leave "+
			"out: put the file itself here", link)
	}
	unused := unusedEntries(test, list)
	if len(unused) > 0 {
		test.Errorf("neverJudge's %q leave nothing out of any listed folder: take them off", unused)
	}
}

// linksBelow are the symbolic links list's entries name or hold below them, in their order.
func linksBelow(test *testing.T, list List) []string {
	test.Helper()
	var links []string
	for _, entry := range list.Paths {
		at := filepath.Join(root, filepath.FromSlash(strings.TrimSuffix(entry, "/")))
		walkError := filepath.WalkDir(at, func(name string, found fs.DirEntry, entryError error) error {
			if entryError != nil {
				return entryError
			}
			if found.Type()&fs.ModeSymlink != 0 {
				links = append(links, name)
			}
			if found.IsDir() && !strings.HasSuffix(entry, "/") {
				return filepath.SkipDir
			}
			return nil
		})
		if walkError != nil {
			test.Fatal(walkError)
		}
	}
	return links
}

// unusedEntries are the entries of list's neverJudge that name no file below a listed folder.
func unusedEntries(test *testing.T, list List) []string {
	test.Helper()
	var places []string
	for _, entry := range list.Paths {
		if strings.HasSuffix(entry, "/") {
			places = append(places, filesBelow(test, filepath.Join(root, filepath.FromSlash(entry)))...)
		}
	}
	var unused []string
	for kind, entries := range map[string][]string{
		"files": list.NeverJudge.Files, "endings": list.NeverJudge.Endings, "folders": list.NeverJudge.Folders,
	} {
		for _, entry := range entries {
			alone := map[string]NeverJudge{
				"files": {Files: []string{entry}}, "endings": {Endings: []string{entry}},
				"folders": {Folders: []string{entry}},
			}[kind]
			if !slices.ContainsFunc(places, alone.Names) {
				unused = append(unused, fmt.Sprintf("%s %s", kind, entry))
			}
		}
	}
	slices.Sort(unused)
	return unused
}
