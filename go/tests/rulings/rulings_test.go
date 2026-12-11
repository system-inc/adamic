// Package rulings holds the guards that keep Adamic.md's rulings and the tree's citations of them true to each other
// (Adamic's three guards on #jczhw6y): every ruling id the tree cites is one Adamic.md declares, every test a ruling
// names is one the tree declares or one the ruling is listed as owed, and every ruling whose test is `NONE` is listed
// as owed. A ruling is cited by its id, `Adamic.md#<section>.<slug>`, never by a line, so a citation can't drift as
// rulings land.
package rulings

import (
	"bytes"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/tests/helpers/tracked"
)

// root is the repository, from this package's directory.
var root = filepath.Join("..", "..", "..")

// anchor is a ruling's id as Adamic.md declares it, at the start of its entry.
var anchor = regexp.MustCompile(`<a id="([a-z]+(?:-[a-z]+)*\.[a-z0-9-]+)"></a>`)

// citation is a ruling's id as the tree cites it.
var citation = regexp.MustCompile(`Adamic\.md#([a-z]+(?:-[a-z]+)*\.[a-z0-9-]*[a-z0-9])`)

// testName is a Go test a ruling's Test field names, and testPath a repository file or glob it names.
var (
	testName = regexp.MustCompile(`\b(Test[A-Z][A-Za-z0-9_]*[A-Za-z0-9])\b`)
	testPath = regexp.MustCompile(
		`(?:^|[\s(,;])((?:go|adamic|examples|dedication)/[A-Za-z0-9_./*-]*\.(?:go|a|ts|json|mjs|md|txt|py|cjs))\b`,
	)
)

// owedLine is an id listed under an owed list, and entryLine the start of any list item.
var (
	owedLine  = regexp.MustCompile("^- \\[`([a-z]+(?:-[a-z]+)*\\.[a-z0-9-]+)`\\]")
	entryLine = regexp.MustCompile(`^\s*(?:- |[0-9]+\. )`)
)

// ruling is one entry of Adamic.md's rulings: its id and its text, the anchor's line and those under it.
type ruling struct {
	id   string
	text string
}

// rulings reads Adamic.md's rulings and its owed lists: the ids under "Rulings whose test is `NONE`" and under
// "Rulings whose test isn't in the tree".
func rulings(test *testing.T) (all []ruling, none, absent []string) {
	test.Helper()
	// Reads: Adamic.md
	data, readError := os.ReadFile(filepath.Join(root, "Adamic.md"))
	if readError != nil {
		test.Fatal(readError)
	}
	list := ""
	var current *ruling
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "#") {
			current = nil
			list = map[string]string{
				"### Rulings whose test is NONE":           "none",
				"### Rulings whose test isn't in the tree": "absent",
			}[line]
			continue
		}
		if match := anchor.FindStringSubmatch(line); match != nil && list == "" {
			all = append(all, ruling{id: match[1], text: line})
			current = &all[len(all)-1]
			continue
		}
		if listed := owedLine.FindStringSubmatch(line); listed != nil {
			switch list {
			case "none":
				none = append(none, listed[1])
			case "absent":
				absent = append(absent, listed[1])
			}
			continue
		}
		if strings.TrimSpace(line) == "" || entryLine.MatchString(line) {
			current = nil
			continue
		}
		if current != nil {
			current.text += "\n" + line
		}
	}
	// A reader that finds no ruling passes every guard by reading nothing.
	if len(all) < 400 || len(none) == 0 {
		test.Fatalf("read %d rulings and %d owed; the reader reads the wrong text", len(all), len(none))
	}
	return all, none, absent
}

// field is a ruling's Test field, the words after "Test: " to the end of its text.
func field(text string) (string, bool) {
	index := strings.Index(text, "Test: ")
	if index < 0 {
		return "", false
	}
	return text[index+len("Test: "):], true
}

// cited are the kinds of file that cite a ruling, by the end of their names: the code, the prose, the fixtures and
// the records that say which ruling they stand on. The root's measurements file, which every landing rewrites, is no
// file a unit may read (#hed1mkb), so the guard names its kinds rather than reading everything.
var cited = []string{
	// Reads: *.go
	".go",
	// Reads: *.md
	".md",
	// Reads: *.json
	".json",
	// Reads: *.ts
	".ts",
	// Reads: *.a
	".a",
	// Reads: *.cjs
	".cjs",
	// Reads: *.mjs
	".mjs",
	// Reads: *.py
	".py",
	// Reads: *.sh
	".sh",
	// Reads: *.txt
	".txt",
	// Reads: *.patch
	".patch",
	// Reads: *.pending
	".pending",
	// Reads: *Cohere.jsonc
	"Cohere.jsonc",
}

// files is every tracked file of those kinds, by its path, its submodules' left to their own repositories.
func files(test *testing.T) map[string][]byte {
	test.Helper()
	entries, filesError := tracked.Files(root)
	if filesError != nil {
		test.Fatal(filesError)
	}
	out := map[string][]byte{}
	for _, entry := range entries {
		if entry.Submodule() || entry.Mode == "120000" ||
			!slices.ContainsFunc(cited, func(end string) bool { return strings.HasSuffix(entry.Path, end) }) {
			continue
		}
		data, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(entry.Path)))
		if readError != nil {
			test.Fatal(readError)
		}
		if !bytes.Contains(data[:min(len(data), 8000)], []byte{0}) {
			out[entry.Path] = data
		}
	}
	return out
}

// Every ruling id cited anywhere in the tree is an id Adamic.md declares, once. Mutants: cite an id Adamic.md doesn't
// declare in a comment; declare an id twice.
func TestEveryCitedRulingIsDeclared(test *testing.T) {
	test.Parallel()
	all, _, _ := rulings(test)
	declared := map[string]int{}
	for _, each := range all {
		declared[each.id]++
	}
	for id, count := range declared {
		if count != 1 {
			test.Errorf("Adamic.md declares %s %d times", id, count)
		}
	}
	cited := 0
	for name, data := range files(test) {
		for _, match := range citation.FindAllSubmatch(data, -1) {
			id := string(match[1])
			if !strings.Contains(id, ".") {
				continue
			}
			cited++
			if declared[id] == 0 {
				test.Errorf("%s cites Adamic.md#%s, which Adamic.md doesn't declare", name, id)
			}
		}
	}
	if cited < 100 {
		test.Fatalf("found %d ruling citations in the tree; the pattern reads the wrong text", cited)
	}
}

// Every test a ruling names is in the tree: a Go test some _test.go declares, a file or glob some tracked path is.
// A ruling whose named Go test no file declares is listed under "Rulings whose test isn't in the tree", and only
// then, so the list says what is owed and shrinks. Mutants: rename a pinning test; name a test file that isn't there.
func TestEveryTestARulingNamesIsInTheTree(test *testing.T) {
	test.Parallel()
	all, _, absent := rulings(test)
	tree := files(test)
	declared := map[string]bool{}
	declaration := regexp.MustCompile(`(?m)^func (Test[A-Za-z0-9_]*)\(`)
	var paths []string
	for name, data := range tree {
		paths = append(paths, name)
		if strings.HasSuffix(name, "_test.go") {
			for _, match := range declaration.FindAllSubmatch(data, -1) {
				declared[string(match[1])] = true
			}
		}
	}
	missing := map[string]bool{}
	for _, each := range all {
		text, ok := field(each.text)
		if !ok || strings.HasPrefix(text, "NONE") {
			continue
		}
		for _, match := range testName.FindAllStringSubmatch(text, -1) {
			if !declared[match[1]] && !declaredFamily(declared, match[1]) {
				missing[each.id] = true
				if !slices.Contains(absent, each.id) {
					test.Errorf("%s names %s, which no _test.go declares, and isn't listed as owed", each.id, match[1])
				}
			}
		}
		for _, match := range testPath.FindAllStringSubmatch(text, -1) {
			named := strings.TrimSuffix(match[1], ".")
			if !slices.ContainsFunc(paths, func(path string) bool { return matches(named, path) }) {
				test.Errorf("%s names %s, which isn't in the tree", each.id, named)
			}
		}
	}
	for _, id := range absent {
		if !missing[id] {
			test.Errorf("%s is listed as owed a test it names, and every test it names is in the tree: take it off", id)
		}
	}
}

// declaredFamily says name is a family's: the tree declares its shards, name_000 and on.
func declaredFamily(declared map[string]bool, name string) bool {
	return declared[name+"_000"] || declared[strings.TrimSuffix(name, "_")+"_000"]
}

// matches says a ruling's named path is path: the same path, a glob over it (its * crossing no slash), or a directory
// above it.
func matches(named, file string) bool {
	if named == file || strings.HasPrefix(file, strings.TrimSuffix(named, "/")+"/") {
		return true
	}
	matched, matchError := path.Match(named, file)
	return matchError == nil && matched
}

// Every ruling whose test reads `NONE` is listed once under "Rulings whose test is `NONE`", and every id listed there
// is such a ruling. Mutants: delete a line of the list; give a listed ruling a test.
func TestEveryRulingWithNoTestIsOwed(test *testing.T) {
	test.Parallel()
	all, none, _ := rulings(test)
	byId := map[string]ruling{}
	for _, each := range all {
		byId[each.id] = each
	}
	listed := map[string]int{}
	for _, id := range none {
		listed[id]++
		text, ok := field(byId[id].text)
		if !ok || !strings.HasPrefix(text, "NONE") {
			test.Errorf("%s is listed as owed a test, and its Test field isn't NONE", id)
		}
		if listed[id] == 2 {
			test.Errorf("%s is listed as owed twice", id)
		}
	}
	for _, each := range all {
		if text, ok := field(each.text); ok && strings.HasPrefix(text, "NONE") && listed[each.id] == 0 {
			test.Errorf("%s's test is NONE, and it isn't listed under Rulings whose test is NONE", each.id)
		}
	}
}
