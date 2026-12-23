package build_sites

import "go/ast"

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
	if !scope.group.variables[name.Name] {
		return
	}
	if scope.declaration == nil && len(stack) > 1 {
		if spec, isSpec := stack[len(stack)-2].(*ast.ValueSpec); isSpec && declares(spec, name) {
			return
		}
	}
	if mention, isUse := mentionOf(name, stack); isUse {
		scope.mentions = append(scope.mentions, mention)
	}
}

// mentionOf is how what a name sits in uses it, the name last in stack, and false for a field, a method or a key of
// the name.
func mentionOf(name *ast.Ident, stack []ast.Node) (walkMention, bool) {
	mention := walkMention{name: name}
	if len(stack) < 2 {
		return mention, false
	}
	switch parent := stack[len(stack)-2].(type) {
	case *ast.SelectorExpr:
		if parent.Sel == name {
			return mention, false
		}
	case *ast.KeyValueExpr:
		if parent.Key == ast.Expr(name) {
			return mention, false
		}
	case *ast.Field:
		if len(stack) > 3 {
			if _, isStruct := stack[len(stack)-4].(*ast.StructType); isStruct && parent.Type != ast.Expr(name) {
				return mention, false
			}
		}
	case *ast.RangeStmt:
		mention.read = parent.X == ast.Expr(name)
	case *ast.CallExpr:
		if parent.Fun != ast.Expr(name) {
			mention.reader = parent
		}
	}
	return mention, true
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
	return mention.read || scope.readsArgument(mention.reader, mention.name)
}

// readsArgument says a call can only read the list it's given as argument, and false for no call.
func (scope *walkScope) readsArgument(call *ast.CallExpr, argument ast.Expr) bool {
	if call == nil {
		return false
	}
	switch {
	case scope.builtin(call, "len"):
		return true
	case scope.builtin(call, "append"):
		return len(call.Args) > 1 && call.Ellipsis.IsValid() && call.Args[len(call.Args)-1] == argument
	}
	importPath, name, own, resolved := scope.callee(call.Fun)
	return resolved && !own && importPath == "slices" && listReaders[name]
}

// builtin says a call is of the language's own function by that name.
func (scope *walkScope) builtin(call *ast.CallExpr, name string) bool {
	function, isName := call.Fun.(*ast.Ident)
	return isName && function.Name == name && scope.predeclared(name)
}

// predeclared says a name is the language's own: nothing the package or the function declares hides it.
func (scope *walkScope) predeclared(name string) bool {
	_, local := scope.locals[name]
	return !local && scope.group.definitions[name] == 0
}

// settleMentions notes each package-level variable the scope does anything with but read, by the first place it does.
func (scope *walkScope) settleMentions() {
	for _, mention := range scope.mentions {
		if scope.group.changed[mention.name.Name] != "" || scope.readsList(mention) {
			continue
		}
		scope.group.changed[mention.name.Name] = scope.placeOf(mention.name)
	}
}

// writtenElement notes an assignment to an element of a list, or to a slice of one: of a local, whose list is then not
// what it was made as, or of a product's Files, which gives the product a path no other site shows.
func (scope *walkScope) writtenElement(written ast.Node, assigned ast.Expr, place *ast.FuncLit) {
	target, element := assigned, false
	for {
		switch typed := target.(type) {
		case *ast.ParenExpr:
			target = typed.X
			continue
		case *ast.IndexExpr:
			if indexedByString(typed) {
				return // a map's element
			}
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
			if element && scope.productFiles(typed) != nil {
				scope.inputs = append(scope.inputs, walkInputs{written: written, field: typed, place: place})
			}
		}
		return
	}
}

// calledList is the list a resolved call returns: the package's own function's, or an imported package's.
func (scope *walkScope) calledList(importPath, name string, own bool) walkList {
	if own {
		list := scope.group.functionList(name)
		list.named = list.why == ""
		return list
	}
	held := scope.group.imported[importPath]
	if held == nil {
		return walkList{parameter: -1, why: "a function result"}
	}
	texts, found := held.Lists[name]
	if !found {
		return walkList{parameter: -1, why: "a function result"}
	}
	list := walkList{parameter: -1, named: true}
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
		if whole.changed == "" {
			whole.changed = part.changed
		}
		whole.named = whole.named || part.named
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
