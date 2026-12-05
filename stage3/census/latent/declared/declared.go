// Package declared finds the file of a Go package that declares a name, so the latent census's tools read and
// overlay lowering's source by what it declares, wherever a refactor moves the declaration.
package declared

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
)

// Function is the one non-test file in directory that declares the plain function name.
func Function(directory, name string) (string, error) {
	return find(directory, "func "+name, func(declaration ast.Decl) bool {
		function, isFunction := declaration.(*ast.FuncDecl)
		return isFunction && function.Recv == nil && function.Name.Name == name
	})
}

// Method is the one non-test file in directory that declares name as a method of receiver, the receiver's type name
// without its star.
func Method(directory, receiver, name string) (string, error) {
	return find(directory, "func ("+receiver+") "+name, func(declaration ast.Decl) bool {
		function, isFunction := declaration.(*ast.FuncDecl)
		return isFunction && function.Name.Name == name && Receiver(function) == receiver
	})
}

// Type is the one non-test file in directory that declares the type name.
func Type(directory, name string) (string, error) {
	return find(directory, "type "+name, func(declaration ast.Decl) bool {
		return DeclaresType(declaration, name)
	})
}

// DeclaresType is whether declaration declares the type name.
func DeclaresType(declaration ast.Decl, name string) bool {
	group, isGroup := declaration.(*ast.GenDecl)
	if !isGroup || group.Tok != token.TYPE {
		return false
	}
	for _, spec := range group.Specs {
		if typeSpec, isType := spec.(*ast.TypeSpec); isType && typeSpec.Name.Name == name {
			return true
		}
	}
	return false
}

// Receiver is the type name of function's receiver, without its star or type arguments, or "" for a plain function.
func Receiver(function *ast.FuncDecl) string {
	if function.Recv == nil || len(function.Recv.List) != 1 {
		return ""
	}
	expression := function.Recv.List[0].Type
	if star, isStar := expression.(*ast.StarExpr); isStar {
		expression = star.X
	}
	switch receiver := expression.(type) {
	case *ast.Ident:
		return receiver.Name
	case *ast.IndexExpr:
		if name, isName := receiver.X.(*ast.Ident); isName {
			return name.Name
		}
	case *ast.IndexListExpr:
		if name, isName := receiver.X.(*ast.Ident); isName {
			return name.Name
		}
	}
	return ""
}

// find is the one non-test .go file in directory with a top-level declaration matches holds for. what names the
// declaration in the error when there's none, or more than one.
func find(directory, what string, matches func(ast.Decl) bool) (string, error) {
	paths, globError := filepath.Glob(filepath.Join(directory, "*.go"))
	if globError != nil {
		return "", globError
	}
	var found []string
	positions := token.NewFileSet()
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, parseFileError := parser.ParseFile(positions, path, nil, parser.SkipObjectResolution)
		if parseFileError != nil {
			return "", parseFileError
		}
		for _, declaration := range file.Decls {
			if matches(declaration) {
				found = append(found, path)
				break
			}
		}
	}
	if len(found) != 1 {
		return "", fmt.Errorf("%s: %d files declare %s, want 1: %v", directory, len(found), what, found)
	}
	return found[0], nil
}
