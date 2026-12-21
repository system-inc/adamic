// Command inventory prints, for each compiler package named on the command line, every // Reads comment its reads
// lines come from with the declaration it sits in and its class, and every run-time path open in its non-test Go code
// as the AST shows it. A scaffold for task #0g4eykb's inventory; it is never landed.
package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// opens are the calls that open a path at run time, by import path and function name.
var opens = map[string]map[string]bool{
	"os": {
		"Open": true, "OpenFile": true, "ReadFile": true, "ReadDir": true, "Stat": true, "Lstat": true,
		"DirFS": true, "Readlink": true, "OpenRoot": true, "OpenInRoot": true, "Getwd": true, "Executable": true,
	},
	"path/filepath": {"WalkDir": true, "Walk": true, "Glob": true, "EvalSymlinks": true, "Abs": true},
	"io/fs":         {"WalkDir": true, "ReadFile": true, "ReadDir": true, "Glob": true, "Sub": true, "Stat": true},
	"os/exec":       {"Command": true, "CommandContext": true, "LookPath": true},
	"io/ioutil":     {"ReadFile": true, "ReadDir": true},
}

func main() {
	root, _ := os.Getwd()
	comments, commentsError := reads_lines.Comments(root)
	if commentsError != nil {
		fmt.Println("comments:", commentsError)
		os.Exit(1)
	}
	for _, compiler := range os.Args[1:] {
		fmt.Printf("\n=== %s\n--- comments\n", compiler)
		byLine := map[string][]reads_lines.Comment{}
		for _, comment := range comments {
			if comment.Package != compiler {
				continue
			}
			line := reads_lines.Line{Package: comment.Package, Declaration: comment.Declaration}
			byLine[line.String()] = append(byLine[line.String()], comment)
		}
		var keys []string
		for key := range byLine {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		guardOnly := 0
		for _, key := range keys {
			all := true
			for _, comment := range byLine[key] {
				all = all && comment.Class == reads_lines.Guard
			}
			if all {
				guardOnly++
			}
			fmt.Printf("LINE %s guardOnly=%t\n", key, all)
			for _, comment := range byLine[key] {
				fmt.Printf("  %s:%d %s %s\n", comment.File, comment.Line, declarationAt(root, comment), comment.Class)
			}
		}
		fmt.Printf("SUMMARY %s lines=%d guardOnly=%d\n--- opens\n", compiler, len(keys), guardOnly)
		printOpens(root, compiler)
	}
}

// declarationAt is the name of the top-level declaration whose span, its doc comment included, holds the comment.
func declarationAt(root string, comment reads_lines.Comment) string {
	files := token.NewFileSet()
	parsed, parseError := parser.ParseFile(files, filepath.Join(root, comment.File), nil, parser.ParseComments)
	if parseError != nil {
		return "(unparsed)"
	}
	for _, declaration := range parsed.Decls {
		start := declaration.Pos()
		var name string
		switch declaration := declaration.(type) {
		case *ast.FuncDecl:
			if declaration.Doc != nil {
				start = declaration.Doc.Pos()
			}
			name = "func " + declaration.Name.Name
			if declaration.Recv != nil {
				name = "method " + declaration.Name.Name
			}
		case *ast.GenDecl:
			if declaration.Doc != nil {
				start = declaration.Doc.Pos()
			}
			var names []string
			for _, spec := range declaration.Specs {
				switch spec := spec.(type) {
				case *ast.ValueSpec:
					for _, each := range spec.Names {
						names = append(names, each.Name)
					}
				case *ast.TypeSpec:
					names = append(names, spec.Name.Name)
				}
			}
			name = declaration.Tok.String() + " " + strings.Join(names, ",")
		}
		first, last := files.Position(start).Line, files.Position(declaration.End()).Line
		if int(comment.Line) >= first && int(comment.Line) <= last {
			return name
		}
	}
	return "(no declaration)"
}

// printOpens prints each open call in the non-test Go files directly in directory, and each go:embed directive.
func printOpens(root string, directory string) {
	names, _ := filepath.Glob(filepath.Join(root, directory, "*.go"))
	sort.Strings(names)
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		files := token.NewFileSet()
		parsed, parseError := parser.ParseFile(files, name, nil, parser.ParseComments)
		relative := path.Join(directory, filepath.Base(name))
		if parseError != nil {
			fmt.Printf("  %s: unparsed: %v\n", relative, parseError)
			continue
		}
		for _, group := range parsed.Comments {
			for _, each := range group.List {
				if strings.HasPrefix(each.Text, "//go:embed") {
					fmt.Printf("  EMBED %s:%d %s\n", relative, files.Position(each.Pos()).Line, each.Text)
				}
			}
		}
		imported := map[string]string{}
		for _, spec := range parsed.Imports {
			importPath, _ := strconv.Unquote(spec.Path.Value)
			local := path.Base(importPath)
			if spec.Name != nil {
				local = spec.Name.Name
			}
			imported[local] = importPath
		}
		for _, declaration := range parsed.Decls {
			function := "(package level)"
			if funcDecl, isFunc := declaration.(*ast.FuncDecl); isFunc {
				function = funcDecl.Name.Name
			}
			ast.Inspect(declaration, func(node ast.Node) bool {
				call, isCall := node.(*ast.CallExpr)
				if !isCall {
					return true
				}
				selector, isSelector := call.Fun.(*ast.SelectorExpr)
				if !isSelector {
					return true
				}
				packageName, isIdentifier := selector.X.(*ast.Ident)
				if !isIdentifier || !opens[imported[packageName.Name]][selector.Sel.Name] {
					return true
				}
				var spelled bytes.Buffer
				_ = printer.Fprint(&spelled, files, call)
				text := strings.Join(strings.Fields(spelled.String()), " ")
				if len(text) > 160 {
					text = text[:160] + "..."
				}
				fmt.Printf("  OPEN %s:%d %s %s\n", relative, files.Position(call.Pos()).Line, function, text)
				return true
			})
		}
	}
}
