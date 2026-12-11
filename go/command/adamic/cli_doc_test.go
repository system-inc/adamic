package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/adamic/tree_walk"
)

// documentation/cli.md is the command's inventory, so its usage block is the usage the binary prints, and every word
// the command matches (a command name, a flag, a target) is a word that usage names. A command or flag added without
// usage, or usage changed without the page, fails here. Mutants: add `case "--quiet":` to build's flag switch, or
// change a word of usage, or of the page's block.
func TestDocumentedUsageIsTheCommands(test *testing.T) {
	test.Parallel()
	page, readError := os.ReadFile(filepath.Join("..", "..", "..", "documentation", "cli.md"))
	if readError != nil {
		test.Fatal(readError)
	}
	if !strings.Contains(string(page), "```text\n"+usage+"\n```\n") {
		test.Errorf("documentation/cli.md's usage block is not the usage go/command/adamic prints:\n%s", usage)
	}
	words := strings.FieldsFunc(usage, func(character rune) bool {
		return character == ' ' || character == '\n' || character == '[' || character == ']'
	})
	for _, matched := range matchedWords(test) {
		if !slices.Contains(words, matched) {
			test.Errorf("go/command/adamic matches %q, which usage doesn't name", matched)
		}
	}
}

// matchedWords are the string literals the command compares an argument with: anything compared with, or switched
// on as, `arguments[...]` or a name assigned from it (flag := arguments[index]), in every one of its source files.
// The census finds them by that shape, not by function name, since build's flags moved from buildWithNative to
// buildWithNativeExports without it noticing, and --debug was parsed with no usage to name it.
func matchedWords(test *testing.T) []string {
	test.Helper()
	sources, globError := filepath.Glob("*.go")
	if globError != nil {
		test.Fatal(globError)
	}
	files := token.NewFileSet()
	var matched []string
	for _, name := range sources {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, parseFileError := parser.ParseFile(files, name, nil, 0)
		if parseFileError != nil {
			test.Fatal(parseFileError)
		}
		for _, declaration := range file.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || function.Body == nil {
				continue
			}
			// The names a function binds to one argument, so `switch flag` reads as `switch arguments[index]`.
			taken := map[string]bool{}
			ast.Inspect(function.Body, func(node ast.Node) bool {
				if assign, ok := node.(*ast.AssignStmt); ok && len(assign.Lhs) == len(assign.Rhs) {
					for index, value := range assign.Rhs {
						if identifier, ok := assign.Lhs[index].(*ast.Ident); ok && isArgument(value, nil) {
							taken[identifier.Name] = true
						}
					}
				}
				return true
			})
			ast.Inspect(function.Body, func(node ast.Node) bool {
				var literals []ast.Expr
				switch node := node.(type) {
				case *ast.BinaryExpr:
					if (node.Op == token.EQL || node.Op == token.NEQ) &&
						(isArgument(node.X, taken) || isArgument(node.Y, taken)) {
						literals = []ast.Expr{node.X, node.Y}
					}
				case *ast.SwitchStmt:
					if node.Tag != nil && isArgument(node.Tag, taken) {
						for _, statement := range node.Body.List {
							clause, ok := statement.(*ast.CaseClause)
							if !ok {
								// Invariant: go/parser puts only case clauses in an expression switch's body.
								test.Fatalf("a switch's body holds a %T, not a case clause", statement)
							}
							literals = append(literals, clause.List...)
						}
					}
				}
				for _, expression := range literals {
					if literal, ok := expression.(*ast.BasicLit); ok && literal.Kind == token.STRING {
						word, unquoteError := strconv.Unquote(literal.Value)
						if unquoteError != nil {
							test.Fatal(unquoteError)
						}
						// An empty string is a value not yet given, never a word typed.
						if word != "" {
							matched = append(matched, word)
						}
					}
				}
				return true
			})
		}
	}
	// A census that finds no command or no build flag passes by matching nothing.
	for _, word := range []string{"build", "--count"} {
		if !slices.Contains(matched, word) {
			test.Fatalf(
				"the census found no %q among the words the command compares an argument with; it reads the wrong shape: %q",
				word,
				matched,
			)
		}
	}
	return matched
}

// isArgument is whether an expression is one of the command's arguments: `arguments[...]`, or a name bound to one.
func isArgument(expression ast.Expr, taken map[string]bool) bool {
	switch expression := expression.(type) {
	case *ast.IndexExpr:
		identifier, ok := expression.X.(*ast.Ident)
		return ok && identifier.Name == "arguments"
	case *ast.Ident:
		return taken[expression.Name]
	}
	return false
}

// documentation/cli.md's citations of files other than Go must hold: every `path:line` a line the file has, and every
// backticked path one the tree has. tree_walk checks the Go ones, whose files can sit anywhere in the tree, so a Go
// edit that breaks a citation reruns the check wherever the file is (#hbq28nr). Mutants: cite a line past a file's end,
// or name a path that isn't there.
func TestDocumentedCitationsResolve(test *testing.T) {
	test.Parallel()
	root := filepath.Join("..", "..", "..")
	page, readError := os.ReadFile(filepath.Join(root, "documentation", "cli.md"))
	if readError != nil {
		test.Fatal(readError)
	}
	lineCitations := 0
	// The page cites docs, setup scripts, oracle hosts, go/compiler/bridge/typescript_go/README.md and the runtime's C
	// sources, each kind declared by its directory, so a new citation of the same kind needs no new line. The C sources
	// are go/compiler/native_runtime's embedded files, which this package's closure holds.
	// Reads: documentation/*.md
	// Reads: go/setup/*.sh
	// Reads: go/tests/oracle/node/*.mjs
	// Reads: go/compiler/bridge/typescript_go/README.md
	for _, match := range tree_walk.Citation.FindAllStringSubmatch(string(page), -1) {
		path, anchor := match[1], match[2]
		if strings.HasSuffix(path, ".go") {
			continue
		}
		if anchor == "" {
			if _, statError := os.Stat(filepath.Join(root, path)); statError != nil {
				test.Errorf("documentation/cli.md names %s, which isn't in the tree", path)
			}
			continue
		}
		lineCitations++
		text, readError := os.ReadFile(filepath.Join(root, path))
		if readError != nil {
			test.Errorf("documentation/cli.md cites %s:%s, which isn't in the tree", path, anchor)
			continue
		}
		lines := strings.Count(string(text), "\n")
		for _, number := range strings.FieldsFunc(
			anchor,
			func(character rune) bool { return character == ',' || character == '-' },
		) {
			if line, parseError := strconv.Atoi(number); parseError != nil || line < 1 || line > lines {
				test.Errorf("documentation/cli.md cites %s:%s, past its %d lines", path, anchor, lines)
			}
		}
	}
	// A page with no line cites would pass every check above, so it fails here instead.
	if lineCitations == 0 {
		test.Fatal("found no line citations in documentation/cli.md; the pattern looks at the wrong text")
	}
}
