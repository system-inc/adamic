package reads_lines

import (
	"go/scanner"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	// spelledName is the name of a function go test runs, or the start of one, inside a string.
	spelledName = regexp.MustCompile(`\b(?:Test|Benchmark|Fuzz|Example)[\pL\pN_]*`)
	// runFlag is go test's -run or a test binary's -test.run inside a string, and the pattern written after it there.
	runFlag = regexp.MustCompile(`(?:^|[^\w-])-(?:test\.)?run(?:$|[= ]+['"]?([^\s'"]*))`)
)

// spelledTests are the names of tests a tree's Go files write in string literals. A run can start a test by such a
// name where no identifier names it, in another package too: a product test that builds a package's test binary and
// runs it with -test.run=^TestDriver$ makes every read TestDriver makes. So a test spelled here is a product root, and
// its reads keep their lines joined. It says too much, a name in an error message among them, which only joins.
type spelledTests struct {
	// whole are the names as written.
	whole map[string]bool
	// starts are the names that match every test whose name one starts, as a -run pattern does: those in a pattern,
	// and, since a pattern can be put together from pieces, every name in the strings of a file that puts one
	// together, but for a kind's word alone (kindWords), which names no test there.
	starts []string
	// unnamed are the files that put a pattern together and name no test in any string, so nothing here says what they
	// start. TestEveryRunPatternSaysWhatItStarts holds each to a reason.
	unnamed []string
}

// kindWords are the words that start every test's name of a kind, by themselves the name of a field, a JSON key or a
// prefix to look for rather than of a test.
var kindWords = []string{"Test", "Benchmark", "Fuzz", "Example", productPrefix}

// spelledTestsIn reads the string literals of names, Go files repository-relative and read under root, comments left
// out. A file that doesn't scan as Go is read as far as the scanner gets.
func spelledTestsIn(root string, names []string) (spelledTests, error) {
	spelled := spelledTests{whole: map[string]bool{}}
	starts := map[string]bool{}
	for _, name := range names {
		source, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if readError != nil {
			return spelledTests{}, readError
		}
		found := spelledInFile(name, source)
		for _, each := range found.names {
			spelled.whole[each] = true
		}
		for _, each := range found.starts {
			if !starts[each] {
				starts[each] = true
				spelled.starts = append(spelled.starts, each)
			}
		}
		if found.assembles && len(found.starts) == 0 {
			spelled.unnamed = append(spelled.unnamed, name)
		}
	}
	return spelled, nil
}

// fileSpelling is what one file's strings spell: the names in them, those that match every test they start, and whether
// a pattern there is put together from pieces, one that names no test after its flag and isn't ^$, which matches none.
type fileSpelling struct {
	names     []string
	starts    []string
	assembles bool
}

// spelledInFile is what the string literals of source, the Go file name, spell.
func spelledInFile(name string, source []byte) fileSpelling {
	var spelled fileSpelling
	var reader scanner.Scanner
	reader.Init(token.NewFileSet().AddFile(name, -1, len(source)), source, nil, 0)
	for {
		_, kind, literal := reader.Scan()
		if kind == token.EOF {
			break
		}
		if kind != token.STRING {
			continue
		}
		text, unquoteError := strconv.Unquote(literal)
		if unquoteError != nil {
			text = literal
		}
		spelled.names = append(spelled.names, spelledName.FindAllString(text, -1)...)
		for _, flag := range runFlag.FindAllStringSubmatch(text, -1) {
			named := spelledName.FindAllString(flag[1], -1)
			spelled.starts = append(spelled.starts, named...)
			spelled.assembles = spelled.assembles || len(named) == 0 && flag[1] != "^$"
		}
	}
	if spelled.assembles {
		for _, each := range spelled.names {
			if !slices.Contains(kindWords, each) {
				spelled.starts = append(spelled.starts, each)
			}
		}
	}
	return spelled
}

// names says a string spells the test called name, whole or by its start.
func (spelled spelledTests) names(name string) bool {
	return spelled.whole[name] || slices.ContainsFunc(spelled.starts, func(start string) bool {
		return strings.HasPrefix(name, start)
	})
}
