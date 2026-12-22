package build_sites

import (
	"fmt"
	"go/ast"
)

// A list a package writes out once is read wherever it's named: a function that only returns it, and a package-level
// variable nothing can change. The rule is by syntax, so it holds a variable to uses that can only read it. Anything
// else, a write, a slice of it, a call it's handed to, leaves the variable unread, and the site that names it says so.

// listReaders are the functions of slices that read a list they're given, and give back a copy or an answer about it.
var listReaders = map[string]bool{"Clone": true, "Concat": true, "Contains": true, "Equal": true}

// goInputs are the build_cache sinks that return the inputs of the go build they name. The build is a site of its own,
// judged for every file it compiles.
var goInputs = map[string]bool{"GoBuildInInputs": true, "GoInputs": true, "GoTestInputs": true}

// A walkMention is a place code names a package-level variable. read says its place alone only reads it (a range over
// it), and reader is the call it's an argument of, which reads it when the function called does.
type walkMention struct {
	name   *ast.Ident
	read   bool
	reader *ast.CallExpr
}

// mentioned notes a name that a package-level variable has, with how the node it sits in uses it. A field, a method or
// a key of the same name is another's. A local of the same name is noted too: which of the two a name means takes the
// blocks they sit in, so a variable sharing its name with a local is one the walker doesn't read.
func (scope *walkScope) mentioned(name *ast.Ident, stack []ast.Node) {
	if !scope.group.variables[name.Name] || len(stack) < 2 {
		return
	}
	mention := walkMention{name: name}
	switch parent := stack[len(stack)-2].(type) {
	case *ast.SelectorExpr:
		if parent.Sel == name {
			return
		}
	case *ast.KeyValueExpr:
		if parent.Key == ast.Expr(name) {
			return
		}
	case *ast.Field:
		if len(stack) > 3 {
			if _, isStruct := stack[len(stack)-4].(*ast.StructType); isStruct && parent.Type != ast.Expr(name) {
				return
			}
		}
	case *ast.ValueSpec:
		if scope.declaration == nil && declares(parent, name) {
			return
		}
	case *ast.RangeStmt:
		mention.read = parent.X == ast.Expr(name)
	case *ast.CallExpr:
		if parent.Fun != ast.Expr(name) {
			mention.reader = parent
		}
	}
	scope.mentions = append(scope.mentions, mention)
}

// declares says a declaration is the one that names name, rather than one whose value mentions it.
func declares(spec *ast.ValueSpec, name *ast.Ident) bool {
	for _, declared := range spec.Names {
		if declared == name {
			return true
		}
	}
	return false
}

// readsList says the mention can only read the variable: a range over it, its length, a spread append copies from, or
// an argument of one of listReaders. The list append adds to isn't one, since what append returns can share its array.
func (scope *walkScope) readsList(mention walkMention) bool {
	if mention.reader == nil {
		return mention.read
	}
	arguments := mention.reader.Args
	switch {
	case scope.builtin(mention.reader, "len"):
		return true
	case scope.builtin(mention.reader, "append"):
		return len(arguments) > 1 && mention.reader.Ellipsis.IsValid() &&
			arguments[len(arguments)-1] == ast.Expr(mention.name)
	}
	importPath, name, own, resolved := scope.callee(mention.reader.Fun)
	return resolved && !own && importPath == "slices" && listReaders[name]
}

// builtin says a call is of the language's own function by that name, which no local or package function hides.
func (scope *walkScope) builtin(call *ast.CallExpr, name string) bool {
	function, isName := call.Fun.(*ast.Ident)
	if !isName || function.Name != name || scope.group.variables[name] {
		return false
	}
	_, local := scope.locals[name]
	_, declared := scope.group.functions[name]
	return !local && !declared
}

// settleMentions notes each package-level variable the scope does anything with but read, by the first place it does.
func (scope *walkScope) settleMentions() {
	for _, mention := range scope.mentions {
		if scope.group.changed[mention.name.Name] != "" || scope.readsList(mention) {
			continue
		}
		position := scope.group.fileSet.Position(mention.name.Pos())
		scope.group.changed[mention.name.Name] = fmt.Sprintf("%s:%d", scope.file.name, position.Line)
	}
}

// writtenElement notes an assignment to an element of a list, or to a slice of one: of a local, whose list is then not
// what it was made as, or of a product's Files, which gives the product a path no other site shows.
func (scope *walkScope) writtenElement(written ast.Node, target ast.Expr, place *ast.FuncLit) {
	element := false
	for {
		switch typed := target.(type) {
		case *ast.ParenExpr:
			target = typed.X
			continue
		case *ast.IndexExpr:
			target, element = typed.X, true
			continue
		case *ast.SliceExpr:
			target, element = typed.X, true
			continue
		case *ast.Ident:
			if element {
				scope.elementsWritten[typed.Name] = true
			}
		case *ast.SelectorExpr:
			if element && typed.Sel.Name == "Files" && scope.importsBuildCache() {
				scope.inputs = append(scope.inputs, walkInputs{written: written, place: place})
			}
		}
		return
	}
}

// variableList is the list a package-level variable holds, when it's given one where it's declared and nothing in the
// package can change it. An exported one can be changed by any package that imports it, so it's never read: a list
// another package needs is a function that returns it.
func (group *walkGroup) variableList(name string) walkList {
	if held, found := group.variableLists[name]; found {
		return held
	}
	// A variable reached from its own list reads as one it can't read, and so does the list.
	group.variableLists[name] = walkList{parameter: -1, why: "a package variable"}
	assignments := group.variableAssignments[name]
	list := walkList{parameter: -1, why: "a package variable"}
	switch {
	case len(assignments) != 1 || assignments[0].value == nil || assignments[0].result >= 0 || group.addressTaken[name]:
	case ast.IsExported(name):
		list.why = "an exported package variable, which any package can change"
	case group.changed[name] != "":
		list.why = "a package variable " + group.changed[name] + " does more than read"
	default:
		list = assignments[0].scope.list(assignments[0].value, assignments[0].place, 0)
	}
	group.variableLists[name] = list
	return list
}

// functionList is the list a plain function returns, when returning it is all the function does: it has one definition,
// no parameter, one result and one statement, and every element is a constant.
func (group *walkGroup) functionList(name string) walkList {
	if held, found := group.functionLists[name]; found {
		return held
	}
	unread := walkList{parameter: -1, why: "a function result"}
	// A function reached from its own list reads as one it can't read, and so does the list.
	group.functionLists[name] = unread
	declarations := group.functions[name]
	if len(declarations) != 1 {
		return unread
	}
	for _, scope := range group.scopes {
		if scope.declaration != declarations[0] {
			continue
		}
		returned := onlyReturns(scope.declaration)
		if returned == nil {
			return unread
		}
		list := scope.list(returned, nil, 0)
		if !list.fixed() {
			return unread
		}
		group.functionLists[name] = list
		return list
	}
	return unread
}

// onlyReturns is the one expression a function with no parameter returns as its only statement, or nil.
func onlyReturns(function *ast.FuncDecl) ast.Expr {
	results := function.Type.Results
	if function.Type.TypeParams != nil || function.Type.Params.NumFields() != 0 || results.NumFields() != 1 ||
		len(results.List[0].Names) != 0 || function.Body == nil || len(function.Body.List) != 1 {
		return nil
	}
	statement, isReturn := function.Body.List[0].(*ast.ReturnStmt)
	if !isReturn || len(statement.Results) != 1 {
		return nil
	}
	return statement.Results[0]
}

// fixed says the whole list is read and every element is a constant.
func (list walkList) fixed() bool {
	if list.why != "" || list.opaque != "" || list.partial || list.parameter >= 0 {
		return false
	}
	for _, value := range list.values {
		if !value.Known || value.partial || value.opaque != "" {
			return false
		}
	}
	return true
}

// lists are the group's functions that only return a list of constants, each with its list.
func (group *walkGroup) lists() map[string][]string {
	lists := map[string][]string{}
	for name := range group.functions {
		list := group.functionList(name)
		if !list.fixed() {
			continue
		}
		texts := make([]string, 0, len(list.values))
		for _, value := range list.values {
			texts = append(texts, value.Text)
		}
		lists[name] = texts
	}
	return lists
}

// calledList is the list a resolved call returns: the package's own function's, or an imported package's.
func (scope *walkScope) calledList(importPath, name string, own bool) walkList {
	if own {
		return scope.group.functionList(name)
	}
	held := scope.group.imported[importPath]
	if held == nil {
		return walkList{parameter: -1, why: "a function result"}
	}
	texts, found := held.Lists[name]
	if !found {
		return walkList{parameter: -1, why: "a function result"}
	}
	list := walkList{parameter: -1}
	for _, text := range texts {
		list.values = append(list.values, knownValue(text))
	}
	return list
}

// goBuildFiles says a selector is the Files of a go build's inputs, held by a local given them once. The build that
// lists them is a site of its own, and so is every place that gives the local's Files a path, so naming them here adds
// none.
func (scope *walkScope) goBuildFiles(selector *ast.SelectorExpr, place *ast.FuncLit, depth int) bool {
	holder, isName := selector.X.(*ast.Ident)
	if !isName || selector.Sel.Name != "Files" {
		return false
	}
	local, declared := scope.locals[holder.Name]
	if !declared {
		return false
	}
	found := false
	scope.localValue(local, place, depth, func(assignment walkAssignment) walkValue {
		call, isCall := assignment.value.(*ast.CallExpr)
		if isCall && assignment.result == 0 {
			importPath, name, own, resolved := scope.callee(call.Fun)
			found = resolved && !own && importPath == BuildCacheImport && goInputs[name]
		}
		return walkValue{parameter: -1}
	})
	return found
}

// joined is the lists one after another as one, which can't be read when any of them can't.
func joined(parts []walkList) walkList {
	whole := walkList{parameter: -1}
	for _, part := range parts {
		whole.partial = whole.partial || part.partial || part.parameter >= 0
		if whole.opaque == "" {
			whole.opaque = part.opaque
		}
		if whole.why == "" {
			whole.why = part.why
		}
		whole.values = append(whole.values, part.values...)
	}
	return whole
}

// copiedInto is an element of the list a copy call writes to, or nil for any other call.
func (scope *walkScope) copiedInto(call *ast.CallExpr) ast.Expr {
	if function, isName := call.Fun.(*ast.Ident); !isName || function.Name != "copy" || len(call.Args) != 2 {
		return nil
	}
	return &ast.IndexExpr{X: call.Args[0]}
}
