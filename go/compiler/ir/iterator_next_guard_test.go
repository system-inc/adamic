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

// IteratorNext steps a generator as GeneratorNext does (#qk8rztp S2c-2b), so every switch in the
// compiler that has a case for GeneratorNext, by its type or by flow's generatorNextType, has one for
// IteratorNext too: a proof, an effect, a throw edge, an emitter. This is the second line behind the
// closed defaults (ir.Inert): a switch that gave GeneratorNext a case of its own did so because the
// default was wrong for a step, and it is wrong for IteratorNext for the same reason. Mutant: the
// IteratorNext case dropped from any one of them, such as go/compiler/lower/readiness.go's call list, and
// this names its file and line.
func TestEverySwitchOverGeneratorNextNamesIteratorNext(test *testing.T) {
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
				generator, iterator := false, false
				for _, statement := range body.List {
					clause, isClause := statement.(*ast.CaseClause)
					if !isClause {
						// Invariant: go/parser puts only case clauses in a switch's body.
						test.Fatalf("a switch's body holds a %T, not a case clause", statement)
					}
					for _, expression := range clause.List {
						switch stepNamed(expression) {
						case "GeneratorNext":
							generator = true
						case "IteratorNext":
							iterator = true
						}
					}
				}
				if generator {
					switches++
					if !iterator {
						test.Errorf(
							"%s: a switch with a case for GeneratorNext has none for IteratorNext",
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
	// The emitters, fresh, split, flow's throws, lowering's proofs and the closed defaults'
	// own cases, the 13 the walk finds today: fewer means the walk no longer finds the compiler.
	if switches < 13 {
		test.Fatalf(
			"found %d switches with a case for GeneratorNext: the walk no longer finds the compiler's",
			switches,
		)
	}
}

// stepNamed is the step a case expression names: GeneratorNext for ir.GeneratorNext or flow's
// generatorNextType, IteratorNext for their twins, and nothing for anything else.
func stepNamed(expression ast.Expr) string {
	switch expression := expression.(type) {
	case *ast.SelectorExpr:
		if name, isName := expression.X.(*ast.Ident); isName && name.Name == "ir" {
			return expression.Sel.Name
		}
	case *ast.Ident:
		switch expression.Name {
		case "GeneratorNext", "generatorNextType":
			return "GeneratorNext"
		case "IteratorNext", "iteratorNextType":
			return "IteratorNext"
		}
	}
	return ""
}
