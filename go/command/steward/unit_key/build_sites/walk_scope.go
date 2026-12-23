package build_sites

import (
	"fmt"
	"go/ast"
	"go/token"
	"path"
	"slices"
	"strconv"
	"strings"
)

// A walkScope is one named function's names, or a file's package-level initializers' when declaration is nil.
type walkScope struct {
	group       *walkGroup
	file        walkFile
	declaration *ast.FuncDecl
	function    string // the function's name: "Type.Method" for a method, "" at package level
	method      bool
	parameters  map[string]int
	variadic    int // the variadic parameter's index, or -1
	locals      map[string]*walkLocal
	// literalParent is each function literal's enclosing literal, nil for one in the named function's own body.
	literalParent map[*ast.FuncLit]*ast.FuncLit
	calls         []walkCall
	returns       []*ast.ReturnStmt // the named function's own returns, never a literal's
	// assigned are the plain assignments (=, and the op-assignments) by name, before settle sorts them into locals'
	// and package variables'.
	assigned map[string][]walkAssignment
	// addressed are the names whose address is taken.
	addressed map[string]bool
	// elementsWritten are the names some code assigns an element of.
	elementsWritten map[string]bool
	// mentions are the places that name a package-level variable.
	mentions []walkMention
	// directories are each name's `name.Dir = value` assignments, the working directory of a command it holds.
	directories map[string][]walkAssignment
	// escapes are where each name is passed, returned, stored or copied whole, so a command it holds leaves the
	// function.
	escapes map[string][]token.Pos
	// runs are where each name's command first runs (commandRuns).
	runs map[string]token.Pos
	// inputs are the places the function gives a product's Inputs.Files paths (inputsSite).
	inputs []walkInputs
	// filesUses are the places the function uses a product's Files other than to give it a value.
	filesUses []walkFilesUse
	// roots are what collect read, and changedLocals changedLocal's answers by name, made when one is first asked for.
	roots         []ast.Node
	changedLocals map[string]string
}

// A walkInputs is a place code gives a product's build_cache.Inputs its Files: an `<inputs>.Files = ...` assignment,
// the Files of a build_cache.Inputs composite literal, a use of `<inputs>.Files` something can write it through
// (usedFiles), or the declaration of a type whose literals give them unseen (holdsInputs). value is what they're given,
// nil where the source doesn't pair one with them: a declaration, a use, an assignment of a call's several results, and
// a literal that names no field, whose Files are never read by their place in the struct. field is the assignment's
// `<inputs>.Files`, nil for any other, and place the innermost function literal it sits in.
type walkInputs struct {
	written ast.Node
	value   ast.Expr
	field   *ast.SelectorExpr
	place   *ast.FuncLit
}

// A walkCall is a call in a scope, with the innermost function literal it sits in and the node it sits directly in.
type walkCall struct {
	call   *ast.CallExpr
	place  *ast.FuncLit
	parent ast.Node
}

// A walkLocal is everything that gives a local name a value in its function. Names are read function-wide, whatever
// block declares them: a name declared twice, even in two blocks, is a variable assigned twice, which fails closed.
type walkLocal struct {
	parameter        int // the named function's parameter it is, or -1
	receiver         bool
	literalParameter bool
	rangeVariable    bool
	addressTaken     bool
	elementsWritten  bool     // some code assigns an element of the list it holds
	declarations     int      // how many places declare a local of the name
	declaredType     ast.Expr // the type written at the last of them, nil for none
	assignments      []walkAssignment
}

type walkAssignment struct {
	value  ast.Expr     // the expression assigned, nil when there's none to read
	result int          // with a multi-value call, which result; -1 otherwise
	place  *ast.FuncLit // the innermost function literal the assignment sits in, nil in the named function's own body
	why    string       // with no value, why
}

func newWalkScope(group *walkGroup, held walkFile, declaration *ast.FuncDecl) *walkScope {
	scope := &walkScope{
		group:           group,
		file:            held,
		declaration:     declaration,
		parameters:      map[string]int{},
		variadic:        -1,
		locals:          map[string]*walkLocal{},
		literalParent:   map[*ast.FuncLit]*ast.FuncLit{},
		assigned:        map[string][]walkAssignment{},
		addressed:       map[string]bool{},
		elementsWritten: map[string]bool{},
		directories:     map[string][]walkAssignment{},
		escapes:         map[string][]token.Pos{},
		runs:            map[string]token.Pos{},
	}
	if declaration == nil {
		return scope
	}
	scope.function = functionName(declaration)
	scope.method = declaration.Recv != nil
	if declaration.Recv != nil {
		for _, field := range declaration.Recv.List {
			for _, name := range field.Names {
				scope.local(name.Name).receiver = true
				scope.declareTyped(name.Name, field.Type)
			}
		}
	}
	index := 0
	for _, field := range declaration.Type.Params.List {
		count := max(len(field.Names), 1)
		for position := 0; position < count; position++ {
			if position < len(field.Names) {
				scope.parameters[field.Names[position].Name] = index
				scope.local(field.Names[position].Name).parameter = index
				scope.declareTyped(field.Names[position].Name, field.Type)
			}
			if _, variadic := field.Type.(*ast.Ellipsis); variadic {
				scope.variadic = index
			}
			index++
		}
	}
	if declaration.Type.Results != nil {
		for _, field := range declaration.Type.Results.List {
			for _, name := range field.Names {
				local := scope.local(name.Name)
				local.assignments = append(local.assignments, walkAssignment{result: -1, why: "a named result"})
				scope.declareTyped(name.Name, field.Type)
			}
		}
	}
	return scope
}

// local is the name's record, made on first sight.
func (scope *walkScope) local(name string) *walkLocal {
	held := scope.locals[name]
	if held == nil {
		held = &walkLocal{parameter: -1}
		scope.locals[name] = held
	}
	return held
}

// collect reads a body for its calls, its returns, and every declaration and assignment of a name, keeping the stack
// of function literals each sits in.
func (scope *walkScope) collect(root ast.Node) {
	scope.roots = append(scope.roots, root)
	var literals []*ast.FuncLit
	var stack []ast.Node
	ast.Inspect(root, func(node ast.Node) bool {
		if node == nil {
			literal, ok := stack[len(stack)-1].(*ast.FuncLit)
			if ok && len(literals) > 0 && literals[len(literals)-1] == literal {
				literals = literals[:len(literals)-1]
			}
			stack = stack[:len(stack)-1]
			return true
		}
		stack = append(stack, node)
		var place *ast.FuncLit
		if len(literals) > 0 {
			place = literals[len(literals)-1]
		}
		switch typed := node.(type) {
		case *ast.Ident:
			scope.mentioned(typed, stack)
		case *ast.FuncLit:
			scope.literalParent[typed] = place
			literals = append(literals, typed)
			for _, fields := range []*ast.FieldList{typed.Type.Params, typed.Type.Results} {
				if fields == nil {
					continue
				}
				for _, field := range fields.List {
					for _, name := range field.Names {
						scope.local(name.Name).literalParameter = true
						scope.declareTyped(name.Name, field.Type)
					}
				}
			}
		case *ast.CallExpr:
			var parent ast.Node
			if len(stack) > 1 {
				parent = stack[len(stack)-2]
			}
			scope.calls = append(scope.calls, walkCall{call: typed, place: place, parent: parent})
			scope.escaped(typed.Args...)
			if target := scope.copiedInto(typed); target != nil {
				scope.writtenElement(typed, target, place)
			}
			if selector, ok := typed.Fun.(*ast.SelectorExpr); ok && commandRuns[selector.Sel.Name] {
				if name, ok := selector.X.(*ast.Ident); ok {
					if first, held := scope.runs[name.Name]; !held || typed.Pos() < first {
						scope.runs[name.Name] = typed.Pos()
					}
				}
			}
		case *ast.ReturnStmt:
			if place == nil {
				scope.returns = append(scope.returns, typed)
			}
			scope.escaped(typed.Results...)
		case *ast.CompositeLit:
			inputsLiteral := scope.inputsType(literalType(stack))
			for index, element := range typed.Elts {
				if keyed, ok := element.(*ast.KeyValueExpr); ok {
					if key, isName := keyed.Key.(*ast.Ident); inputsLiteral && isName && key.Name == "Files" {
						scope.inputs = append(
							scope.inputs,
							walkInputs{written: typed, value: keyed.Value, place: place},
						)
					}
					element = keyed.Value
				} else if inputsLiteral && index == 0 {
					scope.inputs = append(scope.inputs, walkInputs{written: typed, place: place})
				}
				scope.escaped(element)
			}
		case *ast.TypeSpec:
			if scope.holdsInputs(typed.Type) {
				scope.inputs = append(scope.inputs, walkInputs{written: typed, place: place})
			}
			scope.constrained(typed.TypeParams)
			if scope.declaration != nil || place != nil {
				// A type a function declares hides a package of its name, whose functions its methods could stand for.
				local := scope.local(typed.Name.Name)
				local.assignments = append(local.assignments, walkAssignment{result: -1, place: place, why: "a type"})
				scope.declareTyped(typed.Name.Name, nil)
			}
		case *ast.StructType:
			if scope.group.reachesInputs && shapedAsInputs(typed) {
				scope.inputs = append(scope.inputs, walkInputs{written: typed, place: place})
			}
		case *ast.SelectorExpr:
			scope.usedFiles(typed, stack, place)
		case *ast.SendStmt:
			scope.escaped(typed.Value)
		case *ast.ValueSpec:
			scope.escaped(typed.Values...)
		case *ast.AssignStmt:
			scope.assignment(typed, place)
			scope.escaped(typed.Rhs...)
			for _, expression := range typed.Lhs {
				scope.writtenElement(typed, expression, place)
			}
			scope.givenFiles(typed, typed.Lhs, typed.Rhs, place)
			for index, expression := range typed.Lhs {
				selector, ok := expression.(*ast.SelectorExpr)
				if !ok || selector.Sel.Name != "Dir" {
					continue
				}
				if name, ok := selector.X.(*ast.Ident); ok {
					assignment := walkAssignment{result: -1, place: place, why: "Dir assigned by an op-assignment"}
					if len(typed.Lhs) == len(typed.Rhs) && typed.Tok == token.ASSIGN {
						assignment.value, assignment.why = typed.Rhs[index], ""
					}
					scope.directories[name.Name] = append(scope.directories[name.Name], assignment)
				}
			}
		case *ast.IncDecStmt:
			if name, ok := typed.X.(*ast.Ident); ok {
				scope.assigned[name.Name] = append(
					scope.assigned[name.Name],
					walkAssignment{result: -1, place: place, why: "a variable assigned twice"},
				)
			}
		case *ast.RangeStmt:
			for _, expression := range []ast.Expr{typed.Key, typed.Value} {
				if expression != nil {
					scope.writtenElement(typed, expression, place)
					scope.givenFiles(typed, []ast.Expr{expression}, nil, place)
				}
				if name, ok := expression.(*ast.Ident); ok && name.Name != "_" {
					if typed.Tok == token.DEFINE {
						scope.local(name.Name).rangeVariable = true
						scope.declareTyped(name.Name, nil)
					} else {
						scope.assigned[name.Name] = append(
							scope.assigned[name.Name],
							walkAssignment{result: -1, place: place, why: "a loop variable"},
						)
					}
				}
			}
		case *ast.UnaryExpr:
			if name, ok := typed.X.(*ast.Ident); ok && typed.Op == token.AND {
				scope.addressed[name.Name] = true
			}
		case *ast.DeclStmt:
			if declaration, ok := typed.Decl.(*ast.GenDecl); ok {
				scope.declared(declaration, place)
			}
		}
		return true
	})
}

// escaped notes each bare name among expressions as leaving the function where it's written.
func (scope *walkScope) escaped(expressions ...ast.Expr) {
	for _, expression := range expressions {
		if name, ok := expression.(*ast.Ident); ok {
			scope.escapes[name.Name] = append(scope.escapes[name.Name], name.Pos())
		}
	}
}

// commandDirectory is the working directory of an exec.Command, exec.CommandContext or toolchain.Command call's
// command: Known "" (the test's own directory) for a call run where it's made, chained or as a statement; for one held
// in a local, the one Dir it's given, or Known "" when it's given none. A command that leaves the function before it
// runs can be given a Dir the walker never sees, and two Dirs can't be told apart without the flow between them.
func (scope *walkScope) commandDirectory(walked walkCall) walkValue {
	name := ""
	switch parent := walked.parent.(type) {
	case *ast.SelectorExpr:
		if parent.X == walked.call {
			return knownValue("")
		}
	case *ast.ExprStmt:
		return knownValue("")
	case *ast.AssignStmt:
		for index, value := range parent.Rhs {
			if value == walked.call && len(parent.Lhs) == len(parent.Rhs) {
				if variable, ok := parent.Lhs[index].(*ast.Ident); ok {
					name = variable.Name
				}
			}
		}
	case *ast.ValueSpec:
		for index, value := range parent.Values {
			if value == walked.call && len(parent.Names) == len(parent.Values) {
				name = parent.Names[index].Name
			}
		}
	}
	local := scope.locals[name]
	if name == "" || name == "_" || local == nil || local.addressTaken {
		return unreadValue("the command leaves the function")
	}
	if len(local.assignments) > 1 {
		return unreadValue("a variable assigned twice")
	}
	run, runs := scope.runs[name]
	for _, escape := range scope.escapes[name] {
		if !runs || escape < run {
			return unreadValue("the command leaves the function")
		}
	}
	switch directories := scope.directories[name]; {
	case len(directories) == 0:
		return knownValue("")
	case len(directories) > 1:
		return unreadValue("Dir assigned twice")
	case directories[0].value == nil:
		return unreadValue(directories[0].why)
	default:
		return scope.value(directories[0].value, directories[0].place, 0)
	}
}

// assignment notes an assignment statement: a := declares its names here, a plain = or an op-assignment assigns a
// name that may be a package-level variable, which settle sorts out once every declaration is seen.
func (scope *walkScope) assignment(statement *ast.AssignStmt, place *ast.FuncLit) {
	for index, expression := range statement.Lhs {
		name, ok := expression.(*ast.Ident)
		if !ok || name.Name == "_" {
			continue
		}
		assignment := walkAssignment{result: -1, place: place}
		switch {
		case statement.Tok != token.DEFINE && statement.Tok != token.ASSIGN:
			assignment.why = "a variable assigned twice"
		case len(statement.Lhs) == len(statement.Rhs):
			assignment.value = statement.Rhs[index]
		case len(statement.Rhs) == 1:
			if _, call := statement.Rhs[0].(*ast.CallExpr); call {
				assignment.value, assignment.result = statement.Rhs[0], index
			} else if index == 0 {
				assignment.value = statement.Rhs[0]
			} else {
				assignment.why = "a comma-ok result"
			}
		}
		if statement.Tok == token.DEFINE {
			local := scope.local(name.Name)
			local.assignments = append(local.assignments, assignment)
			scope.declareTyped(name.Name, nil)
			if assignment.value != nil && assignment.result < 0 {
				local.declaredType = writtenType(assignment.value)
			}
		} else {
			scope.assigned[name.Name] = append(scope.assigned[name.Name], assignment)
		}
	}
}

// declared notes a var or const declaration inside the function.
func (scope *walkScope) declared(declaration *ast.GenDecl, place *ast.FuncLit) {
	if declaration.Tok != token.VAR && declaration.Tok != token.CONST {
		return
	}
	for _, spec := range declaration.Specs {
		valueSpec, isValueSpec := spec.(*ast.ValueSpec)
		if !isValueSpec {
			continue
		}
		for index, name := range valueSpec.Names {
			if name.Name == "_" {
				continue
			}
			assignment := walkAssignment{result: -1, place: place}
			switch {
			case len(valueSpec.Values) == len(valueSpec.Names):
				assignment.value = valueSpec.Values[index]
			case len(valueSpec.Values) == 1:
				assignment.value, assignment.result = valueSpec.Values[0], index
			case declaration.Tok == token.CONST:
				assignment.why = "an iota constant"
			default:
				assignment.why = "a variable declared without a value"
			}
			local := scope.local(name.Name)
			local.assignments = append(local.assignments, assignment)
			scope.declareTyped(name.Name, valueSpec.Type)
			if valueSpec.Type == nil && assignment.value != nil && assignment.result < 0 {
				local.declaredType = writtenType(assignment.value)
			}
		}
	}
}

// settle sorts the plain assignments and taken addresses: a name the function declares is its own, any other the
// package's.
func (scope *walkScope) settle() {
	for name, assignments := range scope.assigned {
		if local, declared := scope.locals[name]; declared {
			local.assignments = append(local.assignments, assignments...)
			continue
		}
		for _, assignment := range assignments {
			scope.group.variableAssignments[name] = append(
				scope.group.variableAssignments[name],
				walkVariableAssignment{
					scope:  scope,
					value:  assignment.value,
					result: assignment.result,
					place:  assignment.place,
				},
			)
		}
	}
	for name := range scope.addressed {
		if local, declared := scope.locals[name]; declared {
			local.addressTaken = true
		} else {
			scope.group.addressTaken[name] = true
		}
	}
	for name := range scope.elementsWritten {
		if local, declared := scope.locals[name]; declared {
			local.elementsWritten = true
		}
	}
	scope.settleMentions()
	scope.settleFilesUses()
}

// returnsBuilt says whether the function returns, and every return's first result is a built path.
func (scope *walkScope) returnsBuilt() bool {
	if len(scope.returns) == 0 {
		return false
	}
	for _, statement := range scope.returns {
		if len(statement.Results) == 0 || !scope.value(statement.Results[0], nil, 0).Built {
			return false
		}
	}
	return true
}

// within says whether place sits inside literal.
func (scope *walkScope) within(place, literal *ast.FuncLit) bool {
	for current := place; current != nil; current = scope.literalParent[current] {
		if current == literal {
			return true
		}
	}
	return false
}

// value evaluates an expression where it sits, place being the innermost function literal it sits in.
func (scope *walkScope) value(expression ast.Expr, place *ast.FuncLit, depth int) walkValue {
	if depth > walkDepth {
		return unreadValue("a value too deep to read")
	}
	switch typed := expression.(type) {
	case *ast.BasicLit:
		if typed.Kind == token.STRING {
			if text, unquoteError := strconv.Unquote(typed.Value); unquoteError == nil {
				return knownValue(text)
			}
			return unreadValue("a string it can't unquote")
		}
		return knownValue(typed.Value)
	case *ast.ParenExpr:
		return scope.value(typed.X, place, depth+1)
	case *ast.Ident:
		return scope.identifier(typed.Name, place, depth)
	case *ast.BinaryExpr:
		if typed.Op != token.ADD {
			return unreadValue("an expression")
		}
		left, right := scope.value(typed.X, place, depth+1), scope.value(typed.Y, place, depth+1)
		if left.Known && right.Known {
			return knownValue(left.Text + right.Text)
		}
		why := left.Why
		if left.Known || why == "" {
			why = right.Why
		}
		if why == "" {
			why = "a string built from a path"
		}
		return unreadValue(why).fed([]walkValue{left, right})
	case *ast.CallExpr:
		return scope.callResult(typed, 0, place, depth)
	case *ast.IndexExpr:
		if selector, ok := typed.X.(*ast.SelectorExpr); ok &&
			scope.imported(selector.X) == "os" && selector.Sel.Name == "Args" {
			if index, ok := typed.Index.(*ast.BasicLit); ok && index.Value == "0" {
				return walkValue{Value: Value{Self: true}, parameter: -1}
			}
		}
		return unreadValue("a map or slice index")
	case *ast.SelectorExpr:
		if importPath := scope.imported(typed.X); importPath != "" {
			if held := scope.group.imported[importPath]; held != nil && held.BuiltVariables[typed.Sel.Name] {
				return walkValue{Value: Value{Built: true}, parameter: -1}
			}
			return unreadValue("another package's value")
		}
		return unreadValue("a struct field")
	case *ast.StarExpr:
		return unreadValue("a pointer's value")
	case *ast.TypeAssertExpr:
		return unreadValue("a type assertion")
	case *ast.CompositeLit:
		return unreadValue("a composite literal")
	case *ast.FuncLit:
		return unreadValue("a function literal")
	case *ast.SliceExpr:
		return unreadValue("a slice of a value")
	}
	return unreadValue("an expression")
}

// identifier evaluates a name: the function's own first, then the package's.
func (scope *walkScope) identifier(name string, place *ast.FuncLit, depth int) walkValue {
	if local, declared := scope.locals[name]; declared {
		return scope.localValue(local, place, depth, func(assignment walkAssignment) walkValue {
			if assignment.result >= 0 {
				return scope.boundResult(assignment.value, assignment.result, assignment.place, depth+1)
			}
			return scope.value(assignment.value, assignment.place, depth+1)
		})
	}
	if constant, declared := scope.group.constants[name]; declared {
		if constant.value == nil {
			return unreadValue("an iota constant")
		}
		if scope.group.definitions[name] > 1 {
			return unreadValue("a constant defined more than once")
		}
		return constant.scope.value(constant.value, nil, depth+1)
	}
	if scope.group.variables[name] {
		if scope.group.builtVariables[name] {
			return walkValue{Value: Value{Built: true}, parameter: -1}
		}
		return unreadValue("a package variable")
	}
	if _, declared := scope.group.functions[name]; declared {
		return unreadValue("a function value")
	}
	return unreadValue("a name it can't place")
}

// localValue reads a local name: a parameter, or the one assignment it's ever given, read by follow. Anything else is
// a value it can't read, said why.
func (scope *walkScope) localValue(
	local *walkLocal,
	place *ast.FuncLit,
	depth int,
	follow func(walkAssignment) walkValue,
) walkValue {
	switch {
	case local.literalParameter:
		value := unreadValue("a function literal's parameter")
		value.opaque = value.Why
		return value
	case local.receiver:
		return unreadValue("the receiver")
	case local.parameter >= 0 && scope.method:
		value := unreadValue("a method's parameter")
		value.opaque = value.Why
		return value
	case local.parameter >= 0 && (len(local.assignments) > 0 || local.addressTaken || local.elementsWritten):
		value := unreadValue("a parameter assigned in its function")
		value.partial = true
		return value
	case local.parameter >= 0:
		value := unreadValue("a parameter")
		value.parameter = local.parameter
		return value
	case local.rangeVariable:
		return unreadValue("a loop variable")
	case local.addressTaken:
		return unreadValue("a variable whose address is taken")
	case local.elementsWritten:
		return unreadValue("a variable with an element assigned")
	case len(local.assignments) == 0:
		return unreadValue("a name it can't place")
	case len(local.assignments) > 1:
		return unreadValue("a variable assigned twice")
	}
	assignment := local.assignments[0]
	if assignment.place != nil && !scope.within(place, assignment.place) {
		return unreadValue("a closure's variable")
	}
	if assignment.value == nil {
		return unreadValue(assignment.why)
	}
	return follow(assignment)
}

// imported is the import path a package name in this file stands for, or "" when the expression isn't one: a local of
// the same name hides the import.
func (scope *walkScope) imported(expression ast.Expr) string {
	name, ok := expression.(*ast.Ident)
	if !ok {
		return ""
	}
	if _, local := scope.locals[name.Name]; local {
		return ""
	}
	return scope.file.imports[name.Name]
}

// callee resolves a call's function by syntax: pkg.F through the file's imports, F to the package's own function. A
// method value, or a local function, resolves to nothing.
func (scope *walkScope) callee(function ast.Expr) (importPath, name string, own, ok bool) {
	switch typed := function.(type) {
	case *ast.SelectorExpr:
		if importPath := scope.imported(typed.X); importPath != "" {
			return importPath, typed.Sel.Name, false, true
		}
	case *ast.Ident:
		if _, local := scope.locals[typed.Name]; local {
			return "", "", false, false
		}
		if _, declared := scope.group.functions[typed.Name]; declared {
			return scope.group.importPath, typed.Name, true, true
		}
	case *ast.IndexExpr:
		// A generic function instantiated by hand, F[T](...).
		return scope.callee(typed.X)
	}
	return "", "", false, false
}

// callResult is a call's result-th result: a join's path, the test binary, a built path, or a function result.
func (scope *walkScope) callResult(expression ast.Expr, result int, place *ast.FuncLit, depth int) walkValue {
	call, ok := expression.(*ast.CallExpr)
	if !ok {
		return scope.value(expression, place, depth+1)
	}
	importPath, name, own, resolved := scope.callee(call.Fun)
	if !resolved {
		if _, method := call.Fun.(*ast.SelectorExpr); method {
			return unreadValue("a method's result")
		}
		return unreadValue("a function result")
	}
	if result > 0 {
		return unreadValue("a function result")
	}
	switch {
	case (importPath == "path/filepath" || importPath == "path") && name == "Join" && !own:
		return scope.join(call, place, depth)
	case importPath == "os" && name == "Executable" && !own:
		return walkValue{Value: Value{Self: true}, parameter: -1}
	case scope.builtCall(importPath, name, own):
		return walkValue{Value: Value{Built: true}, parameter: -1}
	}
	return unreadValue("a function result")
}

// boundResult is the result-th result of a call a local is bound to once (localValue holds it to one assignment,
// never a parameter's): callResult's reading, or the tool toolchain.Path names when the call is Path of a constant name
// with no slash. Path returns a name holding a slash as itself, which could be a file of the tree, so only a bare name
// is a tool.
func (scope *walkScope) boundResult(expression ast.Expr, result int, place *ast.FuncLit, depth int) walkValue {
	read := scope.callResult(expression, result, place, depth)
	call, isCall := expression.(*ast.CallExpr)
	if !isCall || result != 0 || len(call.Args) != 1 || call.Ellipsis.IsValid() {
		return read
	}
	importPath, name, own, resolved := scope.callee(call.Fun)
	if !resolved || own || importPath != ToolchainImport || name != "Path" {
		return read
	}
	argument := scope.value(call.Args[0], place, depth+1)
	if !argument.Known || argument.partial || argument.opaque != "" || argument.Text == "" ||
		strings.Contains(argument.Text, "/") {
		return read
	}
	read.tool = argument.Text
	return read
}

// builtCall says whether a resolved call returns a built path: a buildcache sink, Product or Get, or a function whose
// reading says it returns one.
func (scope *walkScope) builtCall(importPath, name string, own bool) bool {
	if own {
		return scope.group.built[name]
	}
	if _, sink := siteSinks[importPath][name]; sink && importPath == BuildCacheImport {
		return true
	}
	if builtResults[importPath][name] {
		return true
	}
	held := scope.group.imported[importPath]
	return held != nil && held.Built[name]
}

// join evaluates a filepath.Join or path.Join: Known when every element is, Built beneath a built path, Tail when a
// constant run ends it after a base that isn't constant.
func (scope *walkScope) join(call *ast.CallExpr, place *ast.FuncLit, depth int) walkValue {
	if call.Ellipsis.IsValid() {
		return unreadValue("a join of a spread")
	}
	elements := make([]walkValue, len(call.Args))
	texts := make([]string, len(call.Args))
	known := true
	for index, argument := range call.Args {
		elements[index] = scope.value(argument, place, depth+1)
		texts[index] = elements[index].Text
		known = known && elements[index].Known
	}
	if known {
		return knownValue(path.Join(texts...))
	}
	if len(elements) > 0 && elements[0].Built {
		return walkValue{Value: Value{Built: true}, parameter: -1}.fed(elements)
	}
	run := len(elements)
	for run > 0 && elements[run-1].Known {
		run--
	}
	base := elements[run-1]
	if run == len(elements) {
		if base.Tail {
			return walkValue{Value: Value{Text: base.Text, Tail: true}, parameter: -1}.fed(elements)
		}
		why := base.Why
		if why == "" {
			why = "a join whose last element isn't a constant"
		}
		return unreadValue(why).fed(elements)
	}
	tail := path.Join(texts[run:]...)
	if base.Tail {
		tail = path.Join(base.Text, tail)
	}
	return walkValue{Value: Value{Text: tail, Tail: true}, parameter: -1}.fed(elements)
}

// list reads a slice of strings: a composite literal element by element, append's, slices.Clone's and slices.Concat's
// results, a local's one assignment, a package variable nothing changes (variableList), the result of a function that
// only returns a list (functionList), a parameter whole. The Files of a go build's inputs are none here (goBuildFiles).
// Anything else can't be read, said why.
func (scope *walkScope) list(expression ast.Expr, place *ast.FuncLit, depth int) walkList {
	if depth > walkDepth {
		return walkList{parameter: -1, why: "a list too deep to read"}
	}
	switch typed := expression.(type) {
	case *ast.ParenExpr:
		return scope.list(typed.X, place, depth+1)
	case *ast.Ident:
		if local, declared := scope.locals[typed.Name]; declared {
			var followed walkList
			value := scope.localValue(local, place, depth, func(assignment walkAssignment) walkValue {
				if assignment.result >= 0 {
					followed = walkList{parameter: -1, why: "a function result"}
				} else {
					followed = scope.list(assignment.value, assignment.place, depth+1)
				}
				return walkValue{parameter: -1}
			})
			switch {
			case value.parameter >= 0:
				return walkList{parameter: value.parameter}
			case value.Why != "":
				return walkList{parameter: -1, why: value.Why, partial: value.partial, opaque: value.opaque}
			}
			if followed.changed == "" {
				followed.changed = scope.changedLocal(typed.Name)
			}
			return followed
		}
		if typed.Name == "nil" && scope.predeclared("nil") {
			return walkList{parameter: -1}
		}
		if _, constant := scope.group.constants[typed.Name]; !constant && scope.group.variables[typed.Name] &&
			!scope.group.builtVariables[typed.Name] {
			return scope.group.variableList(typed.Name)
		}
		return walkList{parameter: -1, why: scope.identifier(typed.Name, place, depth).Why}
	case *ast.SelectorExpr:
		if scope.goBuildFiles(typed, place, depth) {
			return walkList{parameter: -1}
		}
	case *ast.CompositeLit:
		list := walkList{parameter: -1}
		for _, element := range typed.Elts {
			if _, keyed := element.(*ast.KeyValueExpr); keyed {
				return walkList{parameter: -1, why: "a keyed composite literal"}
			}
			list.values = append(list.values, scope.element(element, place, depth+1))
		}
		return list
	case *ast.CallExpr:
		if scope.builtin(typed, "append") && len(typed.Args) > 0 {
			return scope.added(scope.list(typed.Args[0], place, depth+1), typed, place, depth)
		}
		importPath, name, own, ok := scope.callee(typed.Fun)
		if ok && !own && importPath == "slices" && name == "Clone" && len(typed.Args) == 1 {
			return scope.list(typed.Args[0], place, depth+1)
		}
		if ok && !own && importPath == "slices" && name == "Concat" && !typed.Ellipsis.IsValid() {
			parts := []walkList{}
			for _, argument := range typed.Args {
				parts = append(parts, scope.list(argument, place, depth+1))
			}
			return joined(parts)
		}
		if ok && len(typed.Args) == 0 && !scope.builtCall(importPath, name, own) {
			return scope.calledList(importPath, name, own)
		}
	}
	value := scope.value(expression, place, depth+1)
	if value.Why == "" {
		value.Why = "a value that isn't a list"
	}
	return walkList{parameter: -1, why: value.Why, partial: value.partial, opaque: value.opaque}
}

// added reads append(base, elements...): base's list, then each element, the last a spread when it's written so.
func (scope *walkScope) added(base walkList, call *ast.CallExpr, place *ast.FuncLit, depth int) walkList {
	parts := []walkList{base}
	rest := call.Args[1:]
	var spread ast.Expr
	if call.Ellipsis.IsValid() && len(rest) > 0 {
		spread, rest = rest[len(rest)-1], rest[:len(rest)-1]
	}
	single := walkList{parameter: -1}
	for _, element := range rest {
		single.values = append(single.values, scope.element(element, place, depth+1))
	}
	parts = append(parts, single)
	if spread != nil {
		parts = append(parts, scope.list(spread, place, depth+1))
	}
	return joined(parts)
}

// element reads one element of a list: a flag written "-name=" + value with value not constant is the flag, with
// value as read, so the flag is said and not taken for an argument it can't read.
func (scope *walkScope) element(expression ast.Expr, place *ast.FuncLit, depth int) walkValue {
	whole := scope.value(expression, place, depth)
	if binary, ok := expression.(*ast.BinaryExpr); ok && binary.Op == token.ADD && !whole.Known {
		prefix := scope.value(binary.X, place, depth+1)
		if prefix.Known && strings.HasPrefix(prefix.Text, "-") && strings.HasSuffix(prefix.Text, "=") &&
			strings.Count(prefix.Text, "=") == 1 {
			flagValue := scope.value(binary.Y, place, depth+1)
			whole.flag = strings.TrimSuffix(prefix.Text, "=")
			whole.flagValue = flagValue.Value
		}
	}
	return whole
}

// variadicList reads a call's variadic arguments from index on: each one written, then a spread when the call ends in
// one.
func (scope *walkScope) variadicList(call *ast.CallExpr, index int, place *ast.FuncLit) walkList {
	if index >= len(call.Args) {
		return walkList{parameter: -1}
	}
	written := call.Args[index:]
	var spread ast.Expr
	if call.Ellipsis.IsValid() {
		spread, written = written[len(written)-1], written[:len(written)-1]
	}
	list := walkList{parameter: -1}
	for _, argument := range written {
		list.values = append(list.values, scope.element(argument, place, 0))
	}
	if spread == nil {
		return list
	}
	spreadList := scope.list(spread, place, 0)
	if spreadList.parameter >= 0 && len(written) == 0 {
		return spreadList
	}
	list.partial = spreadList.partial || spreadList.parameter >= 0
	list.opaque = spreadList.opaque
	if spreadList.named && spreadList.changed != "" {
		spreadList.why = "a list " + spreadList.changed + " does more than read"
	}
	if spreadList.why != "" {
		// A spread it can't read is one argument, said why.
		value := unreadValue(spreadList.why)
		value.opaque = spreadList.opaque
		value.partial = spreadList.partial
		list.values = append(list.values, value)
		return list
	}
	list.values = append(list.values, spreadList.values...)
	return list
}

// site reads a call: a sink's is a site, a wrapper's is the wrapper's site filled from the call. The returned
// parameters are the roles this function's own parameters feed whole, which make it a wrapper.
func (scope *walkScope) site(walked walkCall) (Site, map[string]int, bool) {
	call := walked.call
	importPath, name, own, ok := scope.callee(call.Fun)
	if !ok {
		return Site{}, nil, false
	}
	position := scope.group.fileSet.Position(call.Pos()).Line
	callHash := callTextHash(callText(scope.group.fileSet, scope.file.source, call))
	if sink, found := siteSinks[importPath][name]; found && !own {
		template := Site{
			File:     scope.file.name,
			Line:     position,
			Function: scope.function,
			Call:     path.Base(importPath) + "." + name,
			Kind:     sink.kind,
			Test:     sink.test,
			CallHash: callHash,
		}
		roles := map[string]int{}
		for role, index := range sink.roles {
			roles[role] = index
		}
		if sink.rootModule {
			template.Module = Value{Known: true}
		}
		if sink.fixedTarget != "" {
			template.Targets = []Value{{Text: sink.fixedTarget, Known: true}}
		}
		if _, target := roles["Target0"]; target {
			template.Targets = make([]Value, 1)
		}
		if sink.targetsFrom > 0 {
			roles["Targets"] = sink.targetsFrom
		}
		presets := map[string]walkValue{}
		if _, directory := roles["Directory"]; sink.kind == "Exec" && !directory {
			// The directory is no argument here: it's read from what the call's command is given, and a parameter
			// feeding it is still the wrapper's by the parameter's index.
			roles["Directory"] = -1
			presets["Directory"] = scope.commandDirectory(walked)
		}
		site, parameters := scope.fillSite(template, roles, presets, walked)
		return site, parameters, true
	}
	if wrapper, found := scope.wrapperOf(importPath, name, own); found {
		if own && name == scope.function && !scope.method {
			// A wrapper's call to itself adds nothing its own sink doesn't.
			return Site{}, nil, false
		}
		template := wrapper.Site
		template.Targets = append([]Value(nil), template.Targets...)
		template.Arguments = append([]Value(nil), template.Arguments...)
		template.Flags = append([]Flag(nil), template.Flags...)
		template.File = scope.file.name
		template.Line = position
		template.Function = scope.function
		template.Call = importPath + "." + name
		template.CallHash = callHash
		template.Through = append(
			[]string{fmt.Sprintf("%s:%d %s.%s", scope.file.name, position, importPath, name)},
			wrapper.Site.Through...,
		)
		site, parameters := scope.fillSite(template, wrapper.Parameters, nil, walked)
		return site, parameters, true
	}
	return Site{}, nil, false
}

// wrapperOf is the wrapper a resolved call calls, if it's one: the package's own, or an imported package's.
func (scope *walkScope) wrapperOf(importPath, name string, own bool) (Wrapper, bool) {
	if own {
		wrapper, found := scope.group.wrappers[name]
		return wrapper, found
	}
	held := scope.group.imported[importPath]
	if held == nil {
		return Wrapper{}, false
	}
	wrapper, found := held.Wrappers[name]
	return wrapper, found
}

// fillSite fills a template's roles from a call's arguments, each by its index: a sink's template has every role to
// fill, a wrapper's the ones its parameters feed. A role the caller's own parameter feeds whole is left to fill, in
// the returned parameters, and makes the caller a wrapper. Once an exec's program and arguments are both read, its go
// reading follows.
func (scope *walkScope) fillSite(
	site Site,
	roles map[string]int,
	presets map[string]walkValue,
	walked walkCall,
) (Site, map[string]int) {
	call, place := walked.call, walked.place
	parameters := map[string]int{}
	unknown := []string{}
	var arguments []walkValue
	argumentsRead := false
	for _, role := range orderedRoles(roles) {
		index := roles[role]
		switch {
		case role == "Arguments":
			list := scope.variadicList(call, index, place)
			if list.parameter >= 0 && list.parameter == scope.variadic && list.opaque == "" {
				parameters[role] = list.parameter
				continue
			}
			if list.parameter >= 0 {
				// A slice parameter spread, or a variadic one under another's name, isn't a role a caller fills.
				list.partial = true
			}
			problems := listUnknown("the arguments", list, true)
			unknown = append(unknown, problems...)
			arguments, argumentsRead = list.values, true
			site.Arguments = nil
			for _, value := range list.values {
				site.Arguments = append(site.Arguments, value.siteValue())
				switch {
				case len(problems) > 0:
				case value.parameter >= 0 || value.partial:
					unknown = append(unknown, "the arguments are partly a parameter")
				case value.opaque != "":
					unknown = append(unknown, "an argument is "+value.opaque)
				}
			}
		case role == "Flags":
			if index >= len(call.Args) {
				continue
			}
			list := scope.list(call.Args[index], place, 0)
			if list.parameter >= 0 && list.parameter != scope.variadic {
				parameters[role] = list.parameter
				continue
			}
			if list.parameter >= 0 {
				list.partial = true
			}
			if problems := listUnknown("the build's arguments", list, false); len(problems) > 0 {
				unknown = append(unknown, problems...)
				continue
			}
			reading := readGoArguments(list.values, false)
			site.Flags = append(site.Flags, reading.flags...)
			site.Targets = append(site.Targets, reading.targets...)
			unknown = append(unknown, reading.unknown...)
		case role == "Targets":
			list := scope.variadicList(call, index, place)
			if list.parameter >= 0 {
				unknown = append(unknown, "the packages are a spread of a parameter")
				continue
			}
			unknown = append(unknown, listUnknown("the packages", list, false)...)
			for _, value := range list.values {
				site.Targets = append(site.Targets, value.siteValue())
				if problem := roleUnknown("a target", value); problem != "" {
					unknown = append(unknown, problem)
				}
			}
		default:
			value, preset := presets[role]
			if !preset {
				if index >= len(call.Args) {
					unknown = append(unknown, "the call has no "+strings.ToLower(strings.TrimRight(role, "0123456789")))
					continue
				}
				value = scope.value(call.Args[index], place, 0)
			}
			if value.parameter >= 0 && scope.variadic != value.parameter {
				parameters[role] = value.parameter
				continue
			}
			switch {
			case role == "Module":
				site.Module = value.siteValue()
				unknown = append(unknown, roleUnknown("the module", value))
			case role == "Owner":
				site.Owner = value.siteValue()
				unknown = append(unknown, roleUnknown("the owner", value))
			case role == "Program":
				if value.tool != "" {
					// The tool toolchain.Path resolves, read as its name: an exec of it runs what exec.Command of
					// the name would, so go is still go and an interpreter still an interpreter.
					value = knownValue(value.tool)
				}
				site.Program = value.siteValue()
				unknown = append(unknown, programUnknown(value))
			case role == "Directory":
				site.Directory = value.siteValue()
				if value.partial || value.opaque != "" {
					unknown = append(unknown, "the directory isn't read: "+whyOf(value))
				}
			case strings.HasPrefix(role, "Target"):
				position, positionError := strconv.Atoi(strings.TrimPrefix(role, "Target"))
				if positionError != nil {
					// Every target role is "Target" and a digit, so a role that isn't one fills the first target.
					position = 0
				}
				for len(site.Targets) <= position {
					site.Targets = append(site.Targets, Value{})
				}
				site.Targets[position] = value.siteValue()
				unknown = append(unknown, roleUnknown("a target", value))
			}
		}
	}
	_, programParameter := parameters["Program"]
	_, argumentsParameter := parameters["Arguments"]
	_, programFilled := roles["Program"]
	_, argumentsFilled := roles["Arguments"]
	// An exec's go reading is made once, by the fill that reads the last of its program and arguments: a wrapper whose
	// only role left is its directory keeps the reading its template holds.
	if site.Kind == "Exec" && !programParameter && !argumentsParameter && (programFilled || argumentsFilled) {
		if !argumentsRead {
			for _, value := range site.Arguments {
				arguments = append(arguments, walkValue{Value: value, parameter: -1})
			}
		}
		site.Go = goProgram(site.Program)
		site.Targets, site.Flags, site.Test = nil, nil, false
		if site.Go {
			reading := readGoArguments(arguments, true)
			site.Targets, site.Flags, site.Test = reading.targets, reading.flags, reading.test
			unknown = append(unknown, reading.unknown...)
		}
	}
	_, directoryParameter := parameters["Directory"]
	if site.Kind == "Exec" && site.Go && !directoryParameter && !site.Directory.Known {
		// go's targets and its go.mod are read from its directory, so one the walker can't read can't place them.
		unknown = append(unknown, "the directory isn't read: "+whyOf(walkValue{Value: site.Directory}))
	}
	if site.Kind == "Build" && !hasTargetParameter(parameters) {
		site.Targets = splitTargets(site.Targets)
	}
	site.Unknown = joinUnknown(site.Unknown, unknown...)
	return site, parameters
}

// dotImported notes a dot import of build_cache as a site: its Inputs are then written with nothing that says whose
// they are.
func (scope *walkScope) dotImported() {
	for _, spec := range scope.file.file.Imports {
		importPath, unquoteError := strconv.Unquote(spec.Path.Value)
		if unquoteError == nil && importPath == BuildCacheImport && spec.Name != nil && spec.Name.Name == "." {
			scope.inputs = append(scope.inputs, walkInputs{written: spec})
		}
	}
}

// constrained reads a function's or a type's own type parameters. One that can be build_cache.Inputs is a site: a
// literal of it gives a product its Files under the parameter's name. Each hides a package of its name.
func (scope *walkScope) constrained(parameters *ast.FieldList) {
	if parameters == nil {
		return
	}
	for _, field := range parameters.List {
		if scope.holdsInputs(field.Type) {
			scope.inputs = append(scope.inputs, walkInputs{written: field})
		}
		for _, name := range field.Names {
			local := scope.local(name.Name)
			local.assignments = append(local.assignments, walkAssignment{result: -1, why: "a type parameter"})
		}
	}
}

// shapedAsInputs says a struct type has the fields of build_cache.Inputs: a value of it becomes one with no type
// written, or by a conversion in another package.
func shapedAsInputs(structure *ast.StructType) bool {
	names := []string{}
	for _, field := range structure.Fields.List {
		for _, name := range field.Names {
			names = append(names, name.Name)
		}
	}
	return slices.Equal(names, []string{"Name", "Files", "Flags", "Toolchain", "Modules"})
}

// inputsType says a composite literal's type is build_cache.Inputs, written through the file's import of it.
func (scope *walkScope) inputsType(expression ast.Expr) bool {
	selector, isSelector := expression.(*ast.SelectorExpr)
	if !isSelector || selector.Sel.Name != "Inputs" {
		return false
	}
	name, isName := selector.X.(*ast.Ident)
	return isName && scope.file.imports[name.Name] == BuildCacheImport
}

// holdsInputs says a declared type is build_cache.Inputs under another name, a list, an array, a map or a pointer of
// them, or a struct that embeds one, however deep. Code can give such a type's Files with build_cache.Inputs nowhere in
// it, here or in a package that imports the type, by a literal or, through an embedded field, as a field of its own, so
// the declaration itself is the site, one the walker can't read. An interface that names it is one too, since a type
// parameter it constrains can be it. A struct's named field is none: its literal writes the type.
func (scope *walkScope) holdsInputs(expression ast.Expr) bool {
	switch typed := expression.(type) {
	case *ast.ArrayType:
		return scope.holdsInputs(typed.Elt)
	case *ast.MapType:
		return scope.holdsInputs(typed.Value)
	case *ast.StarExpr:
		return scope.holdsInputs(typed.X)
	case *ast.ParenExpr:
		return scope.holdsInputs(typed.X)
	case *ast.StructType:
		return slices.ContainsFunc(typed.Fields.List, func(field *ast.Field) bool {
			return len(field.Names) == 0 && scope.holdsInputs(field.Type)
		})
	case *ast.InterfaceType:
		return slices.ContainsFunc(typed.Methods.List, func(field *ast.Field) bool {
			return len(field.Names) == 0 && scope.holdsInputs(field.Type)
		})
	case *ast.BinaryExpr:
		return scope.holdsInputs(typed.X) || scope.holdsInputs(typed.Y)
	}
	return scope.inputsType(expression)
}

// literalType is the type of the composite literal stack ends in, as written: its own, or, for one that leaves it out,
// the element type of the array, slice or map literal that holds it, less the pointer of a `*T` element. It is nil for
// a map's key, and where the holder's type is a name, whose elements its syntax doesn't say and whose declaration is
// a site of its own (holdsInputs).
func literalType(stack []ast.Node) ast.Expr {
	if len(stack) == 0 {
		return nil
	}
	literal, isLiteral := stack[len(stack)-1].(*ast.CompositeLit)
	if !isLiteral {
		return nil
	}
	if literal.Type != nil {
		return literal.Type
	}
	holders := stack[:len(stack)-1]
	if len(holders) > 0 {
		if keyed, isKeyed := holders[len(holders)-1].(*ast.KeyValueExpr); isKeyed {
			if keyed.Key == ast.Expr(literal) {
				return nil
			}
			holders = holders[:len(holders)-1]
		}
	}
	var element ast.Expr
	switch holder := literalType(holders).(type) {
	case *ast.ArrayType:
		element = holder.Elt
	case *ast.MapType:
		element = holder.Value
	}
	if pointer, isPointer := element.(*ast.StarExpr); isPointer {
		return pointer.X
	}
	return element
}

// inputsSite is the site of a place code gives a product's Inputs.Files paths: each path a target, every one of which
// must be a constant the walker reads, or the site says why it can't read it (a path built from a parameter, a function
// result, a list it can't follow, a literal that names no field), which fails closed. An assignment that adds nothing
// to the list it already holds (`inputs.Files = slices.Clone(inputs.Files)`) is no site.
func (scope *walkScope) inputsSite(record walkInputs) (Site, bool) {
	list, adds := scope.inputsList(record)
	if !adds {
		return Site{}, false
	}
	if list.changed != "" {
		list = walkList{parameter: -1, why: "a list " + list.changed + " does more than read"}
	}
	site := Site{
		File:     scope.file.name,
		Line:     scope.group.fileSet.Position(record.written.Pos()).Line,
		Function: scope.function,
		Call:     "build_cache.Inputs.Files",
		Kind:     "Inputs",
		CallHash: callTextHash(writtenText(scope.group.fileSet, scope.file.source, record.written)),
	}
	unknown := listUnknown("the product's files", list, false)
	if list.parameter >= 0 {
		unknown = append(unknown, "the product's files are a parameter")
	}
	for _, value := range list.values {
		site.Targets = append(site.Targets, value.siteValue())
		if problem := roleUnknown("a product input", value); problem != "" {
			unknown = append(unknown, problem)
		}
	}
	site.Unknown = joinUnknown("", unknown...)
	return site, true
}

// inputsList is the paths a place gives a product's Files, and whether it gives any it didn't hold before: an
// assignment of append to the same field reads only what it appends, and one of the field itself, or of slices.Clone of
// it, adds nothing. A literal that names no field, and a declared type's literals, give a list it can't read, never
// none.
func (scope *walkScope) inputsList(record walkInputs) (walkList, bool) {
	if record.value == nil {
		return walkList{parameter: -1, why: "no field names the files"}, true
	}
	if record.field != nil && sameField(record.value, record.field) {
		return walkList{parameter: -1}, false
	}
	if call, isCall := record.value.(*ast.CallExpr); isCall && record.field != nil && len(call.Args) > 0 &&
		sameField(call.Args[0], record.field) {
		if scope.builtin(call, "append") {
			list := scope.added(walkList{parameter: -1}, call, record.place, 0)
			return list, len(list.values) > 0 || list.why != "" || list.partial || list.opaque != ""
		}
		importPath, name, own, resolved := scope.callee(call.Fun)
		if resolved && !own && importPath == "slices" && name == "Clone" && len(call.Args) == 1 {
			return walkList{parameter: -1}, false
		}
	}
	return scope.list(record.value, record.place, 0), true
}

// sameField says expression is field: a selector of the same name on the same variable.
func sameField(expression ast.Expr, field *ast.SelectorExpr) bool {
	selector, isSelector := ast.Unparen(expression).(*ast.SelectorExpr)
	if !isSelector || selector.Sel.Name != field.Sel.Name {
		return false
	}
	first, firstName := selector.X.(*ast.Ident)
	second, secondName := field.X.(*ast.Ident)
	return firstName && secondName && first.Name == second.Name
}
