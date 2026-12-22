// Package reads_lines writes the reads lines of the tree's go/command/steward/policy/executors.txt from the // Reads
// comments beside the code that reads (go/internal/reads_lines/reads_comment). Loom's planner and run.py key a
// package's tests on its Go closure, its own files and its reads lines, so a test that reads a file outside them
// declares it with a comment, and the line comes from the comment. A moved file then moves its comment with it, and a
// glob that matches nothing is red in the change that moved the file, in that change's own tree, never in a list kept
// elsewhere.
//
// A `// Reads imports: <glob>` comment, for tests that load the programs the glob names, makes a line for its glob and
// one for each file outside it that those programs' imports lead to (Loaded), so a program that imports another file
// turns the generated lines stale by itself. A file that another glob of the package already holds gets no line.
//
// A line is `reads <package> <glob>`, with `paths` or `generated` after it for those two forms. The package is the
// one the comment's file is nearest, as run.py's readsNearestPackage finds it: the file's own directory when go list
// would list it as a package of the root module, else the nearest such directory above, with the root owning only
// the files directly in it. A comment in no package, under a nested module, say, keys nothing and writes no line.
//
// Each comment also has a class (Class), read from the AST of its directory: which runs of the package's tests reach
// the declaration it sits in. A reads line whose every comment is Guard, declared by tests that make no product and
// nothing else, gets a guard-only line beside it, `guard-only <package> <glob>` with the same mode word after it. The
// reads lines stay as they are for every reader; the unit key reads the guard-only line as the compiler's own unit's
// read and not its consumers' (go/command/steward/unit_key, InventoriedCompilers).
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

	"github.com/system-inc/adamic/go/internal/reads_lines/reads_comment"
	"github.com/system-inc/adamic/go/internal/reads_lines/reads_glob"
	"github.com/system-inc/adamic/go/tests/helpers/tracked"
)

// ExecutorsPath is the file the lines are written into, repository-relative. Its other lines, those that aren't
// reads lines, are kept as they are.
const ExecutorsPath = "go/command/steward/policy/executors.txt"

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

// Loaded is the files a program is loaded from, itself and each file its imports lead to, all repository-relative:
// Files of an apple_imports graph over the tree. The caller hands it in, since that graph takes TypeScript's parser and
// most who import this package, the unit key among them, write no lines and link none of it.
type Loaded func(program string) ([]string, error)

// Generate is the tree's executors.txt as the comments under root make it: the file's lines that aren't reads lines,
// in their order, then the comments' lines, sorted and each once. A tree without the file starts from nothing.
func Generate(root string, loaded Loaded) ([]byte, error) {
	lines, linesError := Lines(root, loaded)
	if linesError != nil {
		return nil, linesError
	}
	existing, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(ExecutorsPath)))
	if readError != nil && !errors.Is(readError, os.ErrNotExist) {
		return nil, readError
	}
	return Render(existing, lines), nil
}

// Render is existing, an executors.txt, with its reads and guard-only lines replaced by lines: every other line kept
// in its order, then lines, one to a line, then the guard-only line of each line that is GuardOnly.
func Render(existing []byte, lines []Line) []byte {
	var rendered bytes.Buffer
	for _, held := range strings.SplitAfter(string(existing), "\n") {
		if held == "" {
			continue
		}
		if IsReadsLine(held) || IsGuardOnlyLine(held) {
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
	for _, line := range lines {
		if line.GuardOnly {
			rendered.WriteString(line.GuardOnlyString() + "\n")
		}
	}
	return rendered.Bytes()
}

// IsReadsLine says a line of an executors.txt is a reads line, one whose first word is reads, as run.py's
// executorMap reads one.
func IsReadsLine(line string) bool {
	fields := strings.Fields(line)
	return len(fields) > 0 && fields[0] == "reads"
}

// IsGuardOnlyLine says a line of an executors.txt is a guard-only line, one whose first word is GuardOnlyWord.
func IsGuardOnlyLine(line string) bool {
	fields := strings.Fields(line)
	return len(fields) > 0 && fields[0] == GuardOnlyWord
}

// Lines is the reads lines of every // Reads comment in the tracked Go files under root outside testdata, sorted and
// each once, GuardOnly when every comment that declares it is Guard. testdata holds fixtures, never a package's own
// files, so run.py's reads guard reads no comment there either; the programs an imports comment names may be there.
func Lines(root string, loaded Loaded) ([]Line, error) {
	paths, pathsError := tracked.PathsUnder(root, ".")
	if pathsError != nil {
		return nil, pathsError
	}
	return linesOf(root, paths, loaded)
}

// linesOf is Lines over paths, root's repository-relative files, the Go ones among them read for comments and the
// programs among them for what they import.
func linesOf(root string, paths []string, loaded Loaded) ([]Line, error) {
	comments, commentsError := commentsIn(root, paths)
	if commentsError != nil {
		return nil, commentsError
	}
	found := map[string]Line{}
	add := func(line Line) {
		held, seen := found[line.String()]
		line.GuardOnly = line.GuardOnly && (!seen || held.GuardOnly)
		found[line.String()] = line
	}
	var imported []Line
	for _, comment := range comments {
		if comment.Package == "" {
			continue
		}
		line := Line{Package: comment.Package, Declaration: comment.Declaration, GuardOnly: comment.Class == Guard}
		if comment.Declaration.Mode == reads_comment.Imports {
			line.Declaration.Mode = reads_comment.Contents
			files, importsError := importsOutside(comment.Declaration.Glob, paths, loaded)
			if importsError != nil {
				return nil, fmt.Errorf("%s:%d: %w", comment.File, comment.Line, importsError)
			}
			for _, file := range files {
				outside := line
				outside.Declaration.Glob = file
				imported = append(imported, outside)
			}
		}
		add(line)
	}
	globs := slices.Collect(maps.Values(found))
	for _, line := range imported {
		// A glob only guard tests declare leaves the consumers' keys, so it holds a file for guard tests alone.
		holds := func(glob Line) bool {
			return glob.Package == line.Package && glob.Declaration.Mode == reads_comment.Contents &&
				(line.GuardOnly || !glob.GuardOnly) && reads_glob.Match(glob.Declaration.Glob, line.Declaration.Glob)
		}
		if !slices.ContainsFunc(globs, holds) {
			add(line)
		}
	}
	var lines []Line
	for _, key := range slices.Sorted(maps.Keys(found)) {
		lines = append(lines, found[key])
	}
	return lines, nil
}

// importsOutside is the files outside glob that the programs it matches among paths are loaded from, sorted and each
// once. A program is an Adamic or a TypeScript source, the two the loader takes by name.
func importsOutside(glob string, paths []string, loaded Loaded) ([]string, error) {
	outside := map[string]bool{}
	for _, name := range paths {
		if path.Ext(name) != ".a" && path.Ext(name) != ".ts" || !reads_glob.Match(glob, name) {
			continue
		}
		files, loadedError := loaded(name)
		if loadedError != nil {
			return nil, loadedError
		}
		for _, file := range files {
			if !reads_glob.Match(glob, file) {
				outside[file] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(outside)), nil
}

// Comment is one // Reads comment: the tracked Go file that holds it, repository-relative, its line counting from 1,
// what it declares, the package nearest the file (NearestPackage), whose reads line it makes, "" when no package owns
// it, and its class, which runs reach it. offset is where it starts in the file, in bytes.
type Comment struct {
	File        string
	Line        uint64
	Declaration reads_comment.Declaration
	Package     string
	Class       Class
	offset      int
}

// Comments is every // Reads comment in the tracked Go files under root outside testdata, each with its package, the
// comments Lines makes lines of, file by file in the order tracked lists them and each file's in its order.
func Comments(root string) ([]Comment, error) {
	paths, pathsError := tracked.PathsUnder(root, ".", "testdata")
	if pathsError != nil {
		return nil, pathsError
	}
	return commentsIn(root, paths)
}

// commentsIn is Comments over paths, root's repository-relative files: each Go file outside testdata is read, each
// comment's package is the one nearest its file in the tree at root, and its class is read from its directory's Go
// files (classifier).
func commentsIn(root string, paths []string) ([]Comment, error) {
	packages := packageDirectories{root: root, known: map[string]bool{}}
	var goFiles []string
	for _, name := range paths {
		if strings.HasSuffix(name, ".go") && !slices.Contains(strings.Split(name, "/"), "testdata") {
			goFiles = append(goFiles, name)
		}
	}
	spelled, spelledError := spelledTestsIn(root, goFiles)
	if spelledError != nil {
		return nil, spelledError
	}
	classes := newClassifier(root, goFiles, spelled)
	var comments []Comment
	for _, name := range goFiles {
		source, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if readError != nil {
			return nil, readError
		}
		found := commentsOf(name, source)
		if len(found) == 0 {
			continue
		}
		owner, owned, ownerError := NearestPackage(path.Dir(name), packages.isPackage)
		if ownerError != nil {
			return nil, fmt.Errorf("%s: %w", name, ownerError)
		}
		for index := range found {
			if owned {
				found[index].Package = owner
			}
			class, classError := classes.classOf(found[index])
			if classError != nil {
				return nil, fmt.Errorf("%s: %w", name, classError)
			}
			found[index].Class = class
		}
		comments = append(comments, found...)
	}
	return comments, nil
}

// commentsOf are the // Reads comments of a Go file's source, as go/scanner reads them: a comment's words inside a
// string or a /* */ comment are no comment, as run.py's readsComments finds them. A file that doesn't scan as Go is
// read as far as the scanner gets.
func commentsOf(name string, source []byte) []Comment {
	if !bytes.Contains(source, []byte("// Reads")) {
		return nil
	}
	files := token.NewFileSet()
	file := files.AddFile(name, -1, len(source))
	var reader scanner.Scanner
	// The scanner's errors are left unreported: a file that doesn't scan is the compiler's to refuse, and what it
	// declares up to there is still declared.
	reader.Init(file, source, nil, scanner.ScanComments)
	var comments []Comment
	for {
		position, kind, text := reader.Scan()
		if kind == token.EOF {
			return comments
		}
		if kind != token.COMMENT {
			continue
		}
		if declaration, declares := reads_comment.Parse(text); declares {
			comments = append(
				comments,
				Comment{
					File:        name,
					Line:        uint64(file.Line(position)),
					Declaration: declaration,
					offset:      file.Offset(position),
				},
			)
		}
	}
}
