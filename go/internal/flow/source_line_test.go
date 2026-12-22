package flow

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// This census uses statement() receivers, never expression Type() receivers.
func TestEveryStatementIsClassified(test *testing.T) {
	test.Parallel()
	classified := map[string]string{}
	for _, name := range []string{"SourceLine", "Debugger", "Break", "Continue", "AllocateEnvironment"} {
		classified[name] = "reads and writes nothing"
	}
	for _, name := range []string{
		"WriteLine",
		"Declare",
		"Assign",
		"Evaluate",
		"Panic",
		"SetIndex",
		"SetProperty",
		"Return",
		"Throw",
	} {
		classified[name] = "operands or stores"
	}
	for _, name := range []string{"If", "Loop", "Block", "ForOf", "Switch", "Try", "Labeled"} {
		classified[name] = "nested control flow"
	}
	found := map[string]bool{}
	// Reads: go/compiler/ir/*.go
	files, globError := filepath.Glob("../../compiler/ir/*.go")
	if globError != nil {
		test.Fatal(globError)
	}
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, parseFileError := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if parseFileError != nil {
			test.Fatal(parseFileError)
		}
		for _, decl := range file.Decls {
			method, ok := decl.(*ast.FuncDecl)
			if !ok || method.Recv == nil || method.Name.Name != "statement" {
				continue
			}
			receiver, isIdentifier := method.Recv.List[0].Type.(*ast.Ident)
			if !isIdentifier {
				test.Errorf("%s: a statement method's receiver is %T, not a plain name", path, method.Recv.List[0].Type)
				continue
			}
			name := receiver.Name
			found[name] = true
			if classified[name] == "" {
				test.Errorf("statement %s is unclassified", name)
			}
		}
	}
	for name := range classified {
		if !found[name] {
			test.Errorf("classified nonstatement %s", name)
		}
	}
	// Exhaustive statement dispatchers must explicitly recognize metadata. Reflection
	// walkers see only File and Line, neither an operand nor a nested statement. Test
	// files and testdata aside, every Go file of the compiler and of go/internal/, go/tests/helpers/ and
	// go/tests/oracle/.
	dispatchers := 0
	for _, root := range []string{
		// Reads: go/compiler/**/*.go
		// Reads paths: go/compiler/*
		"../../compiler",
		// Reads: go/internal/**/*.go
		// Reads paths: go/internal/*
		"..",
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
				if entry.Name() == "testdata" || entry.Name() == "performance" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			file, parseFileError := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if parseFileError != nil {
				return parseFileError
			}
			ast.Inspect(file, func(node ast.Node) bool {
				sw, ok := node.(*ast.TypeSwitchStmt)
				if !ok {
					return true
				}
				debugger, source, exhaustive := false, false, false
				for _, clause := range sw.Body.List {
					caseClause, isCaseClause := clause.(*ast.CaseClause)
					if !isCaseClause {
						test.Errorf("%s: a type switch holds a %T among its cases", path, clause)
						continue
					}
					for _, choice := range caseClause.List {
						if expression, ok := choice.(*ast.SelectorExpr); ok {
							debugger = debugger || expression.Sel.Name == "Debugger"
							source = source || expression.Sel.Name == "SourceLine"
						}
					}
					if caseClause.List == nil {
						ast.Inspect(caseClause, func(node ast.Node) bool {
							if call, ok := node.(*ast.CallExpr); ok {
								if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "panic" {
									exhaustive = true
								}
							}
							return true
						})
					}
				}
				if debugger {
					dispatchers++
					if !source {
						test.Errorf("%s: statement dispatcher loses SourceLine (exhaustive=%t)", path, exhaustive)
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
	// The 13 dispatchers the walk finds today, so a walk that stops reaching part of the tree reds here.
	if dispatchers < 13 {
		test.Fatalf("census found only %d dispatchers", dispatchers)
	}
	sourceLineType := reflect.TypeOf(ir.SourceLine{})
	if sourceLineType.NumField() != 2 ||
		sourceLineType.Field(0).Type.Kind() != reflect.String ||
		sourceLineType.Field(1).Type.Kind() != reflect.Int {
		test.Fatal("SourceLine acquired executable fields")
	}
	test.Logf(
		"%d statement kinds; %d explicit dispatchers; SourceLine reads and writes nothing",
		len(found),
		dispatchers,
	)
}

func TestSourceLineHasNoFlowInstruction(test *testing.T) {
	test.Parallel()
	program := &ir.Program{Main: []ir.Statement{
		ir.SourceLine{File: "fixture.a", Line: 3},
		ir.Evaluate{Value: ir.NumberConstant{Value: 42}},
	}}
	graph := Build(program, -1)
	count := 0
	for _, block := range graph.Blocks {
		count += len(block.Instructions)
	}
	if count != 1 {
		test.Fatalf("SourceLine changed flow: %d instructions", count)
	}
}

// CheckDebugProgram is the external lowerer's test bridge into the ordinary
// four-check corpus. A unique fixture path keeps its marked IR out of products.
func CheckDebugProgram(test *testing.T, path string, program *ir.Program) {
	test.Helper()
	absolute, absolutePathError := filepath.Abs(path)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	entry := &loweredProgram{}
	entry.once.Do(func() { entry.program = program })
	loweredPrograms.Store(absolute, entry)
	test.Cleanup(func() { loweredPrograms.Delete(absolute) })
	checkAllFlowProgram(test, path)
}
