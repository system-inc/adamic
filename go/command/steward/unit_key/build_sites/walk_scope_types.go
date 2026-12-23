package build_sites

import (
	"go/ast"
	"go/token"
	"slices"
	"strings"
)

// A field named Files is a product's unless the source says otherwise, and it says so in two ways: the value it's a
// field of is declared in its function as a type with a Files of its own, or its Files is indexed by a string, which no
// list is. A value whose type the function doesn't write is taken for a product's inputs.

// checkoutImports begins the import path of every package of build_cache's module.
var checkoutImports = strings.TrimSuffix(BuildCacheImport, "go/compiler/build_cache")

// anothersFiles says a field's value isn't a product's inputs, by the one type the function declares it with.
func (scope *walkScope) anothersFiles(field *ast.SelectorExpr) bool {
	name, isName := ast.Unparen(field.X).(*ast.Ident)
	if !isName {
		return false
	}
	local, declared := scope.locals[name.Name]
	if !declared || local.declarations != 1 || local.declaredType == nil {
		return false
	}
	declaredType := ast.Unparen(local.declaredType)
	if pointer, isPointer := declaredType.(*ast.StarExpr); isPointer {
		declaredType = ast.Unparen(pointer.X)
	}
	switch typed := declaredType.(type) {
	case *ast.StructType:
		return ownFiles(typed)
	case *ast.Ident:
		_, isLocal := scope.locals[typed.Name]
		return !isLocal && scope.group.definitions[typed.Name] == 1 && scope.group.ownFiles[typed.Name]
	case *ast.SelectorExpr:
		importPath := scope.imported(typed.X)
		imported := scope.group.imported[importPath]
		switch {
		case importPath == "" || importPath == BuildCacheImport:
			return false
		case imported != nil:
			return !imported.ReachesInputs || imported.OwnFiles[typed.Sel.Name]
		}
		// A package outside the checkout imports nothing of it.
		return !strings.HasPrefix(importPath, checkoutImports)
	}
	return false
}

// ownFiles says a struct type has a field of its own named Files and isn't build_cache.Inputs' shape: a selector takes
// a struct's own field before one it embeds.
func ownFiles(structure *ast.StructType) bool {
	return !shapedAsInputs(structure) && slices.ContainsFunc(structure.Fields.List, func(field *ast.Field) bool {
		return slices.ContainsFunc(field.Names, func(name *ast.Ident) bool { return name.Name == "Files" })
	})
}

// indexedByString says an expression is an index by a constant string, which only a map takes.
func indexedByString(expression ast.Node) bool {
	indexed, isIndexed := expression.(*ast.IndexExpr)
	if !isIndexed {
		return false
	}
	index, isLiteral := indexed.Index.(*ast.BasicLit)
	return isLiteral && index.Kind == token.STRING
}

// declareTyped notes a declaration of the local named name with the type written there, nil for none.
func (scope *walkScope) declareTyped(name string, declaredType ast.Expr) {
	local := scope.local(name)
	local.declarations++
	local.declaredType = declaredType
}

// writtenType is the type an expression's own syntax gives it: a literal's, a pointer to one's or an assertion's, and
// nil for any other expression.
func writtenType(expression ast.Expr) ast.Expr {
	switch typed := ast.Unparen(expression).(type) {
	case *ast.CompositeLit:
		return typed.Type
	case *ast.TypeAssertExpr:
		return typed.Type
	case *ast.UnaryExpr:
		if literal, isLiteral := ast.Unparen(typed.X).(*ast.CompositeLit); isLiteral && typed.Op == token.AND {
			return literal.Type
		}
	}
	return nil
}
