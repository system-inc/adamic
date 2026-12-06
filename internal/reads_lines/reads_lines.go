// Package reads_lines writes the reads lines of the tree's cloud/fast-gate/executors.txt from the // Reads comments
// beside the code that reads (internal/reads_lines/reads_comment). Loom's planner and run.py key a package's tests on
// its Go closure, its own files and its reads lines, so a test that reads a file outside them declares it with a
// comment, and the line comes from the comment. A moved file then moves its comment with it, and a glob that matches
// nothing is red in the change that moved the file, in that change's own tree, never in a list kept elsewhere.
//
// A line is `reads <package> <glob>`, with `paths` or `generated` after it for those two forms. The package is the
// one the comment's file is nearest, as run.py's readsNearestPackage finds it: the file's own directory when go list
// would list it as a package of the root module, else the nearest such directory above, with the root owning only
// the files directly in it. A comment in no package, under a nested module, say, keys nothing and writes no line.
package reads_lines

import (
	"bytes"
	"errors"
	"fmt"
	"go/build"
	"go/scanner"
	"go/token"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/system-inc/adamic/internal/reads_lines/reads_comment"
	"github.com/system-inc/adamic/internal/tracked"
)

// ExecutorsPath is the file the lines are written into, repository-relative. Its other lines, those that aren't
// reads lines, are kept as they are.
const ExecutorsPath = "cloud/fast-gate/executors.txt"

// gateContext is the build context the gate lists packages in: go list on a Linux box with cgo, so a package whose
// every file is built for another operating system is no package to it, and a comment in one belongs to the package
// above. The planner and run.py both list on Linux, and fixing the platform here makes the lines the same wherever
// they are generated.
var gateContext = func() build.Context {
	context := build.Default
	context.GOOS = "linux"
	context.GOARCH = "amd64"
	context.CgoEnabled = true
	return context
}()

// Generate is the tree's executors.txt as the comments under root make it: the file's lines that aren't reads lines,
// in their order, then every comment's line, sorted and each once. A tree without the file starts from nothing.
func Generate(root string) ([]byte, error) {
	lines, linesError := Lines(root)
	if linesError != nil {
		return nil, linesError
	}
	existing, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(ExecutorsPath)))
	if readError != nil && !errors.Is(readError, os.ErrNotExist) {
		return nil, readError
	}
	return Render(existing, lines), nil
}

// Render is existing, an executors.txt, with its reads lines replaced by lines: every other line kept in its order,
// then lines, one to a line.
func Render(existing []byte, lines []Line) []byte {
	var rendered bytes.Buffer
	for _, held := range strings.SplitAfter(string(existing), "\n") {
		if held == "" {
			continue
		}
		if fields := strings.Fields(held); len(fields) > 0 && fields[0] == "reads" {
			continue
		}
		rendered.WriteString(held)
		if !strings.HasSuffix(held, "\n") {
			rendered.WriteString("\n")
		}
	}
	for _, line := range lines {
		rendered.WriteString(line.String() + "\n")
	}
	return rendered.Bytes()
}

// Lines is the reads line of every // Reads comment in the tracked Go files under root outside testdata, sorted and
// each once. testdata holds fixtures, never a package's own files, so run.py's reads guard reads no comment there
// either.
func Lines(root string) ([]Line, error) {
	paths, pathsError := tracked.PathsUnder(root, ".", "testdata")
	if pathsError != nil {
		return nil, pathsError
	}
	return linesOf(root, paths)
}

// linesOf is Lines over paths, root's repository-relative files, the Go ones among them read for comments.
func linesOf(root string, paths []string) ([]Line, error) {
	packages := packageDirectories{root: root, known: map[string]bool{}}
	found := map[string]Line{}
	for _, name := range paths {
		if !strings.HasSuffix(name, ".go") || slices.Contains(strings.Split(name, "/"), "testdata") {
			continue
		}
		source, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if readError != nil {
			return nil, readError
		}
		declarations := commentDeclarations(name, source)
		if len(declarations) == 0 {
			continue
		}
		owner, owned, ownerError := packages.nearest(path.Dir(name))
		if ownerError != nil {
			return nil, fmt.Errorf("%s: %w", name, ownerError)
		}
		if !owned {
			continue
		}
		for _, declaration := range declarations {
			line := Line{Package: owner, Declaration: declaration}
			found[line.String()] = line
		}
	}
	var lines []Line
	for _, key := range slices.Sorted(maps.Keys(found)) {
		lines = append(lines, found[key])
	}
	return lines, nil
}

// commentDeclarations are what the // comments of a Go file's source declare, as go/scanner reads them: a comment's
// words inside a string or a /* */ comment are no comment, as run.py's readsComments finds them. A file that doesn't
// scan as Go is read as far as the scanner gets.
func commentDeclarations(name string, source []byte) []reads_comment.Declaration {
	if !bytes.Contains(source, []byte("// Reads")) {
		return nil
	}
	files := token.NewFileSet()
	var reader scanner.Scanner
	// The scanner's errors are left unreported: a file that doesn't scan is the compiler's to refuse, and what it
	// declares up to there is still declared.
	reader.Init(files.AddFile(name, -1, len(source)), source, nil, scanner.ScanComments)
	var declarations []reads_comment.Declaration
	for {
		_, kind, text := reader.Scan()
		if kind == token.EOF {
			return declarations
		}
		if kind != token.COMMENT {
			continue
		}
		if declaration, declares := reads_comment.Parse(text); declares {
			declarations = append(declarations, declaration)
		}
	}
}
