package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// usage is the command's inventory, so the words it names and the words the command matches are the same words, both
// ways: every word the command compares an argument with (a command name, a flag, a target) is one usage names, and
// every command and flag usage names is a string the command's source holds. A command or flag added without usage,
// or usage naming one the code dropped, fails here. --help prints usage, then reference (help.go). Mutants: add
// `case "--quiet":` to build's flag switch, or add `[--quiet]` to usage's build line.
func TestUsageIsTheCommands(test *testing.T) {
	test.Parallel()
	words := strings.FieldsFunc(usage, func(character rune) bool {
		return character == ' ' || character == '\n' || character == '[' || character == ']' || character == '|'
	})
	for _, matched := range matchedWords(test) {
		if !slices.Contains(words, matched) {
			test.Errorf("go/command/adamic matches %q, which usage doesn't name", matched)
		}
	}
	literals := sourceLiterals(test)
	named := 0
	for index, word := range words {
		command := index > 0 && words[index-1] == "adamic" && !strings.HasPrefix(word, "-")
		if !command && !strings.HasPrefix(word, "-") {
			continue
		}
		named++
		if !literals[word] {
			test.Errorf("usage names %q, which no string in go/command/adamic's source says", word)
		}
	}
	// A census that reads no word passes by checking nothing.
	if named < 10 {
		test.Fatalf("usage named only %d commands and flags; the census reads the wrong text: %q", named, words)
	}
}

// sourceLiterals are every string literal in the command's non-test source files, unquoted.
func sourceLiterals(test *testing.T) map[string]bool {
	test.Helper()
	sources, globError := filepath.Glob("*.go")
	if globError != nil {
		test.Fatal(globError)
	}
	literals := map[string]bool{}
	files := token.NewFileSet()
	for _, name := range sources {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, parseFileError := parser.ParseFile(files, name, nil, 0)
		if parseFileError != nil {
			test.Fatal(parseFileError)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			if literal, ok := node.(*ast.BasicLit); ok && literal.Kind == token.STRING {
				if word, unquoteError := strconv.Unquote(literal.Value); unquoteError == nil {
					literals[word] = true
				}
			}
			return true
		})
	}
	return literals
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
				"the census found no %q among the words the command compares an argument with; it reads the wrong "+
					"shape: %q",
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
