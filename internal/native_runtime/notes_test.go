package native_runtime

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The process's stderr is named in one place in internal/native and internal/native_runtime, Options.NotesWriter, the
// default for a build that hands no writer of its own. Every cache note (a unit or main.c compiled uncached, a cold
// check's mismatch, a runtime built without its lock) goes through the writer the build was handed, so a caller or a
// test can take them, and Loom still reads them on stderr by default. It reads every non-test Go file of the two
// packages, whatever its build constraint, and names each use of os.Stderr outside the method. Mutant:
// internal/native's objectKeyer saying its note with fmt.Fprintf(os.Stderr, ...) in place of its notes writer.
func TestOnlyNotesWriterNamesStderr(test *testing.T) {
	test.Parallel()
	inMethod := 0
	for _, directory := range []string{
		".",
		// Reads: internal/native/*.go
		"../native",
	} {
		entries, readDirectoryError := os.ReadDir(directory)
		if readDirectoryError != nil {
			test.Fatal(readDirectoryError)
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
				continue
			}
			path := filepath.Join(directory, entry.Name())
			fileSet := token.NewFileSet()
			file, parseFileError := parser.ParseFile(fileSet, path, nil, 0)
			if parseFileError != nil {
				test.Fatal(parseFileError)
			}
			// A generator beside the package (case_generate.go, `go:build ignore`) is a command of its own, whose
			// stderr is its own to write.
			if file.Name.Name == "main" {
				continue
			}
			for _, use := range stderrUses(file) {
				if directory == "." && use.function == "Options.NotesWriter" {
					inMethod++
					continue
				}
				test.Errorf(
					"%s names os.Stderr outside Options.NotesWriter; write to the build's notes writer instead",
					fileSet.Position(use.position),
				)
			}
		}
	}
	if inMethod != 1 {
		test.Errorf(
			"Options.NotesWriter names os.Stderr %d times, not once as the default for a build that sets no Notes",
			inMethod,
		)
	}
}

// A stderrUse is one place a file names the os package's Stderr, and the function it sits in, a method as
// <receiver type>.<name>, or "" at the top level.
type stderrUse struct {
	position token.Pos
	function string
}

// stderrUses are the places file names os.Stderr, through os's import under whatever name the file gives it.
func stderrUses(file *ast.File) []stderrUse {
	names := map[string]bool{}
	for _, imported := range file.Imports {
		if path, unquoteError := strconv.Unquote(imported.Path.Value); unquoteError != nil || path != "os" {
			continue
		}
		if imported.Name == nil {
			names["os"] = true
		} else {
			names[imported.Name.Name] = true
		}
	}
	var uses []stderrUse
	for _, declaration := range file.Decls {
		function := ""
		if functionDeclaration, isFunction := declaration.(*ast.FuncDecl); isFunction {
			function = functionDeclaration.Name.Name
			if functionDeclaration.Recv != nil && len(functionDeclaration.Recv.List) == 1 {
				receiver := functionDeclaration.Recv.List[0].Type
				if star, isStar := receiver.(*ast.StarExpr); isStar {
					receiver = star.X
				}
				if identifier, isIdentifier := receiver.(*ast.Ident); isIdentifier {
					function = identifier.Name + "." + function
				}
			}
		}
		ast.Inspect(declaration, func(node ast.Node) bool {
			selector, isSelector := node.(*ast.SelectorExpr)
			if !isSelector || selector.Sel.Name != "Stderr" {
				return true
			}
			if qualifier, isIdentifier := selector.X.(*ast.Ident); isIdentifier && names[qualifier.Name] {
				uses = append(uses, stderrUse{selector.Pos(), function})
			}
			return true
		})
	}
	return uses
}
