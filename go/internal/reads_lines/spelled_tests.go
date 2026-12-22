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

// spelledName is the name of a function go test runs, or the start of one, inside a string.
var spelledName = regexp.MustCompile(`\b(?:Test|Benchmark|Fuzz|Example)[\pL\pN_]*`)

// spelledTests are the names of tests a tree's Go files write in string literals. A run can start a test by such a
// name where no identifier names it, in another package too: a product test that builds a package's test binary and
// runs it with -test.run=^TestDriver$ makes every read TestDriver makes. So a test spelled here is a product root, and
// its reads keep their lines joined. It says too much, a name in an error message among them, which only joins. What it
// doesn't follow is a name put together from pieces, and a part of a name alone in a string that isn't a -run pattern.
type spelledTests struct {
	// whole are the names as written.
	whole map[string]bool
	// starts are the names written in a -run pattern, which matches every test whose name one starts.
	starts []string
}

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
		if !spelledName.Match(source) {
			continue
		}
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
			isPattern := strings.Contains(text, "-run") || strings.Contains(text, "test.run")
			for _, found := range spelledName.FindAllString(text, -1) {
				spelled.whole[found] = true
				if isPattern && !starts[found] {
					starts[found] = true
					spelled.starts = append(spelled.starts, found)
				}
			}
		}
	}
	return spelled, nil
}

// names says a string spells the test called name, whole or as the start a -run pattern matches it by.
func (spelled spelledTests) names(name string) bool {
	return spelled.whole[name] || slices.ContainsFunc(spelled.starts, func(start string) bool {
		return strings.HasPrefix(name, start)
	})
}
