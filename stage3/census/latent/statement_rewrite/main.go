// Instrument exactly lowering.statement, retaining its body and normal calls.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"strings"
)

// printed is node as gofmt prints it, or "" for no node.
func printed(node ast.Node) string {
	if node == nil {
		return ""
	}
	var buffer bytes.Buffer
	if nodeError := format.Node(&buffer, token.NewFileSet(), node); nodeError != nil {
		// Invariant: every node printed is a type the parser made, a node format prints.
		panic(nodeError)
	}
	return buffer.String()
}

// fieldTypes prints a parameter or result list's types in order, one per declared name, without the names.
func fieldTypes(fields *ast.FieldList) string {
	types := []string{}
	if fields != nil {
		for _, field := range fields.List {
			for range max(1, len(field.Names)) {
				types = append(types, printed(field.Type))
			}
		}
	}
	return strings.Join(types, ", ")
}

func main() {
	if runError := run(os.Args[1:]); runError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, runError)
		os.Exit(1)
	}
}

// run rewrites the input file's lowering.statement into the output file, writing nothing when it fails.
func run(arguments []string) error {
	if len(arguments) != 2 {
		return errors.New("usage: statement_rewrite input output")
	}
	fs := token.NewFileSet()
	file, parseFileError := parser.ParseFile(fs, arguments[0], nil, parser.ParseComments)
	if parseFileError != nil {
		return parseFileError
	}
	matches := []*ast.FuncDecl{}
	for _, declaration := range file.Decls {
		if candidate, ok := declaration.(*ast.FuncDecl); ok {
			if candidate.Name.Name == "latentStatementRaw" {
				return errors.New("latent statement rewrite: lowering.statement: raw method already exists")
			}
			if candidate.Name.Name == "statement" &&
				candidate.Recv != nil &&
				len(candidate.Recv.List) == 1 &&
				printed(candidate.Recv.List[0].Type) == "*lowering" {
				matches = append(matches, candidate)
			}
		}
	}
	if len(matches) != 1 {
		return fmt.Errorf(
			"latent statement rewrite: lowering.statement: expected exactly one function, found %d",
			len(matches),
		)
	}
	statement := matches[0]
	// The types are the contract, not the names: Diagnostics' debug source lines (f2cf1ebb) name the results so a
	// defer can prepend a marker, and the raw method keeps its own names under the unnamed wrapper (#mdaed6m).
	if fieldTypes(statement.Type.Params) != "*ast.Node" ||
		fieldTypes(statement.Type.Results) != "[]ir.Statement, error" {
		return errors.New(
			"latent statement rewrite: lowering.statement: unsupported signature " + printed(statement.Type),
		)
	}
	statement.Name.Name = "latentStatementRaw"
	wrapper, parseFileError := parser.ParseFile(
		fs,
		"wrapper.go",
		"package lower\nfunc (lowering *lowering) statement(node *ast.Node)([]ir.Statement,error){return lowering.latentStatement(node)}",
		0,
	)
	if parseFileError != nil {
		// Invariant: the wrapper is this command's own fixed source, which parses.
		panic(parseFileError)
	}
	file.Decls = append(file.Decls, wrapper.Decls[0])
	var out bytes.Buffer
	if nodeError := format.Node(&out, fs, file); nodeError != nil {
		return nodeError
	}
	return os.WriteFile(arguments[1], out.Bytes(), 0o600)
}
