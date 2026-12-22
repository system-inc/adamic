package ir

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// FunctionLength is an inert numeric metadata read like Length. Keep explicit
// Length cases in compiler proofs and emitters from overlooking the new node.
func TestEverySwitchOverLengthNamesFunctionLength(test *testing.T) {
	test.Parallel()
	// Test files and testdata aside, every Go file of the compiler, and of go/internal/ and go/tests/helpers/.
	files := token.NewFileSet()
	switches := 0
	for _, root := range []string{
		// Reads: go/compiler/**/*.go
		// Reads paths: go/compiler/*
		"..",
		// Reads: go/internal/**/*.go
		// Reads paths: go/internal/*
		"../../internal",
		// Reads: go/tests/helpers/**/*.go
		// Reads paths: go/tests/helpers/*
		"../../tests/helpers",
		// Reads: go/tests/oracle/**/*.go
		// Reads paths: go/tests/oracle/*
		"../../tests/oracle",
	} {
		walkError := filepath.WalkDir(root, func(path string, entry fs.DirEntry, pathError error) error {
			if pathError != nil {
				return pathError
			}
			if entry.IsDir() {
				if entry.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			file, parseFileError := parser.ParseFile(files, path, nil, 0)
			if parseFileError != nil {
				return parseFileError
			}
			ast.Inspect(file, func(node ast.Node) bool {
				var body *ast.BlockStmt
				switch statement := node.(type) {
				case *ast.SwitchStmt:
					body = statement.Body
				case *ast.TypeSwitchStmt:
					body = statement.Body
				default:
					return true
				}
				length, functionLength := false, false
				for _, statement := range body.List {
					clause, isClause := statement.(*ast.CaseClause)
					if !isClause {
						// Invariant: go/parser puts only case clauses in a switch's body.
						test.Fatalf("a switch's body holds a %T, not a case clause", statement)
					}
					for _, expression := range clause.List {
						switch functionLengthNamed(expression) {
						case "Length":
							length = true
						case "FunctionLength":
							functionLength = true
						}
					}
				}
				if length {
					switches++
					if !functionLength {
						test.Errorf(
							"%s: a switch with a case for Length has none for FunctionLength",
							files.Position(node.Pos()),
						)
					}
				}
				return true
			})
			return nil
		})
		if walkError != nil {
			test.Fatal(walkError)
		}
	}
	// The emitters, freshness analysis and explicit read proofs: the 10 the walk finds today, so a walk
	// that stops reaching part of the tree reds here.
	if switches < 10 {
		test.Fatalf("found %d switches with a case for Length: the walk no longer finds the compiler's", switches)
	}
}

func functionLengthNamed(expression ast.Expr) string {
	switch expression := expression.(type) {
	case *ast.SelectorExpr:
		if name, ok := expression.X.(*ast.Ident); ok && name.Name == "ir" {
			return expression.Sel.Name
		}
	case *ast.Ident:
		return expression.Name
	}
	return ""
}
