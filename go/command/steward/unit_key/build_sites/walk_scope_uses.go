package build_sites

import (
	"fmt"
	"go/ast"
	"go/token"
	"slices"
)

// A list is what it was made as only while nothing can write to it, and Go lets a slice be written through any other
// name for it. So a local list a product is given is held to uses that can only read it, as a package variable is
// (readsList), and so is a product's own Files. By syntax alone one use is told from another by what it sits in.

// A walkFilesUse is a place code uses a product's Files other than to give it a value: the field, the expression as
// it's used, its parentheses with it, what that sits in, and the innermost function literal.
type walkFilesUse struct {
	field  *ast.SelectorExpr
	used   ast.Expr
	within []ast.Node
	place  *ast.FuncLit
}

// changedLocal is the first place the function does more than read the local list named name, "" when it never does. A
// product's Files is a place to give it: what's written there afterwards is a site of its own (usedFiles).
func (scope *walkScope) changedLocal(name string) string {
	if scope.changedLocals == nil {
		scope.changedLocals = map[string]string{}
		for _, root := range scope.roots {
			scope.noteChangedLocals(root)
		}
	}
	return scope.changedLocals[name]
}

// noteChangedLocals notes each local root does more than read, by the first place it does.
func (scope *walkScope) noteChangedLocals(root ast.Node) {
	var stack []ast.Node
	ast.Inspect(root, func(visited ast.Node) bool {
		if visited == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		stack = append(stack, visited)
		name, isName := visited.(*ast.Ident)
		if !isName || scope.changedLocals[name.Name] != "" {
			return true
		}
		within := stack[:len(stack)-1]
		if _, declared := scope.locals[name.Name]; !declared || namesALocal(name, within) {
			return true
		}
		mention, isUse := mentionOf(name, stack)
		if isUse && !scope.givenToFiles(name, within) && !scope.readsList(mention) {
			scope.changedLocals[name.Name] = scope.placeOf(name)
		}
		return true
	})
}

// placeOf is where code sits, as "<file>:<line>".
func (scope *walkScope) placeOf(written ast.Node) string {
	return fmt.Sprintf("%s:%d", scope.file.name, scope.group.fileSet.Position(written.Pos()).Line)
}

// namesALocal says a name sits where a local is declared or given a value whole, which localValue counts: the left of
// an assignment, a declaration's names, a range's key and value, and a function literal's parameters.
func namesALocal(name *ast.Ident, within []ast.Node) bool {
	if len(within) == 0 {
		return true
	}
	switch parent := within[len(within)-1].(type) {
	case *ast.AssignStmt:
		return slices.Contains(parent.Lhs, ast.Expr(name))
	case *ast.ValueSpec:
		return declares(parent, name)
	case *ast.RangeStmt:
		return parent.Key == ast.Expr(name) || parent.Value == ast.Expr(name)
	case *ast.Field:
		return parent.Type != ast.Expr(name)
	}
	return false
}

// givenToFiles says an expression is the whole value a product's Files is given, by a literal's field or by an
// assignment that pairs it with one.
func (scope *walkScope) givenToFiles(expression ast.Expr, within []ast.Node) bool {
	if len(within) < 2 {
		return false
	}
	switch parent := within[len(within)-1].(type) {
	case *ast.KeyValueExpr:
		key, isName := parent.Key.(*ast.Ident)
		return isName && key.Name == "Files" && parent.Value == expression &&
			scope.inputsType(literalType(within[:len(within)-1]))
	case *ast.AssignStmt:
		index := slices.Index(parent.Rhs, expression)
		return index >= 0 && parent.Tok == token.ASSIGN && len(parent.Lhs) == len(parent.Rhs) &&
			scope.productFiles(parent.Lhs[index]) != nil
	}
	return false
}

// productFiles is the `<value>.Files` an expression is, its parentheses off, where the package's code can hold a
// product's inputs, and nil for anything else. The walker reads types by syntax alone, so any value's Files there is
// read as a product's: one that isn't names paths the key is then held to, which keys more, never less.
func (scope *walkScope) productFiles(expression ast.Expr) *ast.SelectorExpr {
	field, isField := ast.Unparen(expression).(*ast.SelectorExpr)
	if !isField || field.Sel.Name != "Files" || !scope.group.reachesInputs || scope.imported(field.X) != "" {
		return nil
	}
	return field
}

// givenFiles notes each product's Files an assignment or a range gives a value: the value beside it, or none where the
// two sides don't pair (`inputs.Files, err = listed()`), which is a site the walker can't read.
func (scope *walkScope) givenFiles(written ast.Node, targets, values []ast.Expr, place *ast.FuncLit) {
	for index, target := range targets {
		field := scope.productFiles(target)
		if field == nil {
			continue
		}
		record := walkInputs{written: written, field: field, place: place}
		if len(targets) == len(values) {
			record.value = values[index]
		}
		scope.inputs = append(scope.inputs, record)
	}
}

// usedFiles notes a use of a product's Files that may do more than read it: handed to a function, under another name,
// sliced, returned, or its address or an element's taken. Whatever holds it then can give the product a path no other
// site shows. An assignment to it is givenFiles', and one to an element writtenElement's.
func (scope *walkScope) usedFiles(field *ast.SelectorExpr, stack []ast.Node, place *ast.FuncLit) {
	if scope.productFiles(field) == nil {
		return
	}
	used, within := outOfParentheses(field, stack[:len(stack)-1])
	if len(within) == 0 {
		return
	}
	switch parent := within[len(within)-1].(type) {
	case *ast.AssignStmt:
		if slices.Contains(parent.Lhs, used) {
			return
		}
	case *ast.RangeStmt, *ast.BinaryExpr:
		return // read, compared, or given by givenFiles
	case *ast.CallExpr:
		if parent.Fun == used {
			return // a method of the name
		}
	case *ast.IndexExpr:
		_, above := outOfParentheses(parent, within[:len(within)-1])
		if len(above) == 0 || !takesAddress(above[len(above)-1]) {
			return // an element read, or assigned
		}
	}
	if indexedByString(within[len(within)-1]) {
		return
	}
	scope.filesUses = append(
		scope.filesUses,
		walkFilesUse{field: field, used: used, within: slices.Clone(within), place: place},
	)
}

// outOfParentheses is an expression with the parentheses it sits in, and what those sit in.
func outOfParentheses(expression ast.Expr, within []ast.Node) (ast.Expr, []ast.Node) {
	outer, above := expression, within
	for len(above) > 0 {
		parenthesized, isParenthesized := above[len(above)-1].(*ast.ParenExpr)
		if !isParenthesized {
			break
		}
		outer, above = parenthesized, above[:len(above)-1]
	}
	return outer, above
}

func takesAddress(parent ast.Node) bool {
	unary, isUnary := parent.(*ast.UnaryExpr)
	return isUnary && unary.Op == token.AND
}

// settleFilesUses keeps the places that give another type's Files a value out of the scope's inputs (anothersFiles),
// and makes a site the walker can't read of each use of a product's Files that does more than read it. Both wait until
// every local is known, since a local hides a package or a builtin of its name.
func (scope *walkScope) settleFilesUses() {
	scope.inputs = slices.DeleteFunc(scope.inputs, func(record walkInputs) bool {
		return record.field != nil && scope.anothersFiles(record.field)
	})
	for _, use := range scope.filesUses {
		parent := use.within[len(use.within)-1]
		call, _ := parent.(*ast.CallExpr)
		if scope.anothersFiles(use.field) || scope.givenToFiles(use.used, use.within) || scope.addsToItself(use) ||
			scope.readsArgument(call, use.used) || scope.writesElement(use.field) {
			continue
		}
		scope.inputs = append(scope.inputs, walkInputs{written: parent, field: use.field, place: use.place})
	}
}

// writesElement says a place already noted assigns an element of field, whatever slice of it that element is reached
// through.
func (scope *walkScope) writesElement(field *ast.SelectorExpr) bool {
	return slices.ContainsFunc(scope.inputs, func(record walkInputs) bool { return record.field == field })
}

// addsToItself says a use is the list an append adds to where the same field is given what it returns, which
// inputsList reads.
func (scope *walkScope) addsToItself(use walkFilesUse) bool {
	if len(use.within) < 2 {
		return false
	}
	call, isCall := use.within[len(use.within)-1].(*ast.CallExpr)
	statement, isAssignment := use.within[len(use.within)-2].(*ast.AssignStmt)
	if !isCall || !isAssignment || !scope.builtin(call, "append") || len(call.Args) == 0 || call.Args[0] != use.used ||
		statement.Tok != token.ASSIGN || len(statement.Lhs) != len(statement.Rhs) {
		return false
	}
	field := scope.productFiles(statement.Lhs[slices.Index(statement.Rhs, ast.Expr(call))])
	return field != nil && sameField(use.field, field)
}
