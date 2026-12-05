// Package refusal_rewrite instruments only the refusal walkers used by the latent census.
package refusal_rewrite

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
)

const function = "lowering.refuse"

func fail(message string, arguments ...any) error {
	return fmt.Errorf("latent refusal rewrite: %s: %s", function, fmt.Sprintf(message, arguments...))
}

func ident(node ast.Node, name string) bool {
	ident, ok := node.(*ast.Ident)
	return ok && ident.Name == name
}

// printed is node as gofmt prints it, or "" for no node, as a variable declared without a type has no type to print.
func printed(node ast.Node) string {
	if node == nil {
		return ""
	}
	var buffer bytes.Buffer
	if nodeError := format.Node(&buffer, token.NewFileSet(), node); nodeError != nil {
		// Invariant: every node printed is one the parser made, an expression, a statement or a declaration, each a
		// node format prints.
		panic(nodeError)
	}
	return buffer.String()
}

// statements parses our fixed instrumentation, never compiler source substitutions.
func statements(text string) []ast.Stmt {
	file, parseFileError := parser.ParseFile(
		token.NewFileSet(),
		"instrument.go",
		"package lower\nfunc instrument(){"+text+"}",
		0,
	)
	if parseFileError != nil {
		// Invariant: text is this package's own fixed instrumentation, which parses.
		panic(parseFileError)
	}
	instrument, isFunction := file.Decls[0].(*ast.FuncDecl)
	if !isFunction {
		// Invariant: the wrapper around text declares one function and nothing else.
		panic(fmt.Sprintf("latent refusal rewrite: the instrumentation wrapper parsed as a %T", file.Decls[0]))
	}
	return instrument.Body.List
}

// Rewrite retains production refuse and appends a separate measurement-only clone.
// Every supported walker must have its own error binding and exactly one child walk.
func Rewrite(source []byte) ([]byte, error) {
	fs := token.NewFileSet()
	file, parseFileError := parser.ParseFile(fs, "refuse.go", source, 0)
	if parseFileError != nil {
		return nil, fail("cannot parse the file that declares lowering.refuse: %v", parseFileError)
	}
	var matches []*ast.FuncDecl
	for _, declaration := range file.Decls {
		candidate, ok := declaration.(*ast.FuncDecl)
		if ok &&
			candidate.Name.Name == "refuse" &&
			candidate.Recv != nil &&
			len(candidate.Recv.List) == 1 &&
			printed(candidate.Recv.List[0].Type) == "*lowering" {
			matches = append(matches, candidate)
		}
		if ok && candidate.Name.Name == "latentRefuse" {
			return nil, fail("latentRefuse already exists")
		}
	}
	if len(matches) != 1 {
		return nil, fail("expected exactly one function, found %d", len(matches))
	}
	original := matches[0]
	if printed(original.Type) != "func(module *ast.SourceFile) error" ||
		len(original.Recv.List[0].Names) != 1 ||
		original.Recv.List[0].Names[0].Name != "lowering" {
		return nil, fail("unsupported signature")
	}
	var text bytes.Buffer
	if nodeError := format.Node(&text, fs, original); nodeError != nil {
		return nil, fail("cannot clone: %v", nodeError)
	}
	cloneFile, parseFileError := parser.ParseFile(fs, "latent-refuse.go", "package lower\n"+text.String(), 0)
	if parseFileError != nil {
		return nil, fail("cannot clone: %v", parseFileError)
	}
	clone, isFunction := cloneFile.Decls[0].(*ast.FuncDecl)
	if !isFunction {
		return nil, fail("cannot clone: the clone parsed as a %T", cloneFile.Decls[0])
	}
	clone.Name.Name = "latentRefuse"
	var collision bool
	ast.Inspect(clone.Body, func(node ast.Node) bool {
		if ident(node, "latentStop") {
			collision = true
		}
		return true
	})
	if collision {
		return nil, fail("reserved instrumentation name latentStop is already used")
	}
	walkers := map[string]*ast.FuncLit{}
	bindings := map[string]bool{}
	for _, statement := range clone.Body.List {
		if declaration, ok := statement.(*ast.DeclStmt); ok {
			if group, ok := declaration.Decl.(*ast.GenDecl); ok && group.Tok == token.VAR {
				for _, spec := range group.Specs {
					valueSpec, ok := spec.(*ast.ValueSpec)
					if ok && printed(valueSpec.Type) == "error" {
						for _, name := range valueSpec.Names {
							bindings[name.Name] = true
						}
					}
				}
			}
		}
		if assignment, ok := statement.(*ast.AssignStmt); ok && len(assignment.Lhs) == 1 && len(assignment.Rhs) == 1 {
			if literal, ok := assignment.Rhs[0].(*ast.FuncLit); ok {
				name, ok := assignment.Lhs[0].(*ast.Ident)
				if !ok || (name.Name != "visit" && name.Name != "contracts") {
					return nil, fail("unexpected visitor assignment %s", printed(assignment.Lhs[0]))
				}
				if walkers[name.Name] != nil {
					return nil, fail("duplicate visitor %s", name.Name)
				}
				walkers[name.Name] = literal
			}
		}
	}
	if walkers["visit"] == nil || !bindings["found"] {
		return nil, fail("missing visit function or found error binding")
	}
	if (walkers["contracts"] != nil) != bindings["contractError"] {
		return nil, fail("contracts function and contractError binding must occur together")
	}
	unexpectedLiteral := false
	ast.Inspect(clone.Body, func(node ast.Node) bool {
		if literal, ok := node.(*ast.FuncLit); ok {
			if literal != walkers["visit"] && literal != walkers["contracts"] {
				unexpectedLiteral = true
			}
			return false
		}
		return true
	})
	if unexpectedLiteral {
		return nil, fail("unexpected function literal outside refusal visitors")
	}
	for name, walker := range walkers {
		binding := "found"
		if name == "contracts" {
			binding = "contractError"
		}
		if printed(walker.Type) != "func(node *ast.Node) bool" {
			return nil, fail("%s has unsupported signature", name)
		}
		// Removing the original recursive walk ensures our defer walks children exactly once.
		count := 0
		ast.Inspect(walker.Body, func(node ast.Node) bool {
			if _, ok := node.(*ast.FuncLit); ok {
				return false
			}
			if expression, ok := node.(*ast.ExprStmt); ok {
				if call, ok := expression.X.(*ast.CallExpr); ok && len(call.Args) == 1 && ident(call.Args[0], name) {
					if selector, ok := call.Fun.(*ast.SelectorExpr); ok &&
						ident(selector.X, "node") &&
						selector.Sel.Name == "ForEachChild" {
						expression.X = ast.NewIdent("nil")
						count++
					}
				}
			}
			return true
		})
		if count != 1 {
			return nil, fail("%s expected one child walk, found %d", name, count)
		}
		// Replace the temporary marker structurally, including walks inside conditionals.
		eraseWalks(walker.Body)
		walker.Type.Results.List[0].Names = []*ast.Ident{ast.NewIdent("latentStop")}
		prefix := statements(`
if latentFullEnabled() && node.Kind == ast.KindFunctionDeclaration {
    outerOwner := latentFindingOwner
    latentFindingOwner = lowering.program.Where(node)
    defer func(){ latentFindingOwner = outerOwner }()
    if len(lowering.latentBodyDiagnostics(node.Body())) > 0 { ` +
			`latentNestedDeclarations(node.Body(), ` + name + `); return false }
} else {
    if node.Parent != nil && node.Parent.Kind == ast.KindSourceFile { latentFindingOwner = lowering.program.Where(node) }
    if node.Kind == ast.KindFunctionDeclaration && node.Parent != nil && node.Parent.Kind == ast.KindSourceFile && len(lowering.program.LatentDiagnosticsIn(node.Body())) > 0 { return false }
}
` + fmt.Sprintf(`defer func(){ latentRecord(%s); %s = nil; node.ForEachChild(%s); latentStop = false }()`,
			binding, binding, name))
		walker.Body.List = append(prefix, walker.Body.List...)
	}
	// Module metadata returns are outside the visitors. Collect each directive and pragma.
	directives := 0
	for index, statement := range clone.Body.List {
		conditional, ok := statement.(*ast.IfStmt)
		if !ok || printed(conditional.Cond) != "len(module.CommentDirectives) > 0" {
			continue
		}
		if conditional.Init != nil || conditional.Else != nil || len(conditional.Body.List) < 2 {
			return nil, fail("unsupported directive loop")
		}
		first, ok := conditional.Body.List[0].(*ast.AssignStmt)
		if !ok ||
			first.Tok != token.DEFINE ||
			len(first.Lhs) != 1 ||
			!ident(first.Lhs[0], "directive") ||
			len(first.Rhs) != 1 ||
			printed(first.Rhs[0]) != "module.CommentDirectives[0]" {
			return nil, fail("missing directive binding")
		}
		directivesAssignment, isAssignment := statements("_ = module.CommentDirectives")[0].(*ast.AssignStmt)
		if !isAssignment {
			// Invariant: the fixed text is one assignment statement.
			panic("latent refusal rewrite: the directives' assignment parsed as another statement")
		}
		clone.Body.List[index] = &ast.RangeStmt{
			Key:   ast.NewIdent("_"),
			Value: ast.NewIdent("directive"),
			Tok:   token.DEFINE,
			X:     directivesAssignment.Rhs[0],
			Body:  &ast.BlockStmt{List: conditional.Body.List[1:]},
		}
		directives++
	}
	if directives != 1 {
		return nil, fail("expected one directive scan, found %d", directives)
	}
	// Top-level module preflights may return only their own local error, named for the preflight
	// (referenceRefusalError for lowering.referenceRefusal).
	preflightReturns := map[*ast.ReturnStmt]bool{}
	for _, statement := range clone.Body.List {
		conditional, ok := statement.(*ast.IfStmt)
		if !ok || conditional.Init == nil || conditional.Else != nil || len(conditional.Body.List) != 1 {
			continue
		}
		condition, ok := conditional.Cond.(*ast.BinaryExpr)
		if !ok || condition.Op != token.NEQ || !ident(condition.Y, "nil") {
			continue
		}
		init, ok := conditional.Init.(*ast.AssignStmt)
		if !ok || init.Tok != token.DEFINE || len(init.Lhs) != 1 || len(init.Rhs) != 1 {
			continue
		}
		call, ok := init.Rhs[0].(*ast.CallExpr)
		if !ok || len(call.Args) != 1 || !ident(call.Args[0], "module") || call.Ellipsis.IsValid() {
			continue
		}
		method, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || !ident(method.X, "lowering") {
			continue
		}
		binding := method.Sel.Name + "Error"
		if !ident(condition.X, binding) || !ident(init.Lhs[0], binding) {
			continue
		}
		ret, ok := conditional.Body.List[0].(*ast.ReturnStmt)
		if ok && len(ret.Results) == 1 && ident(ret.Results[0], binding) {
			preflightReturns[ret] = true
		}
	}
	outerReturns := 0
	var badReturn bool
	ast.Inspect(clone.Body, func(node ast.Node) bool {
		if _, ok := node.(*ast.FuncLit); ok {
			return false
		}
		ret, ok := node.(*ast.ReturnStmt)
		if !ok {
			return true
		}
		if len(ret.Results) != 1 {
			badReturn = true
			return false
		}
		value := ret.Results[0]
		allowed := ident(value, "found") || ident(value, "contractError") || preflightReturns[ret]
		if unary, ok := value.(*ast.UnaryExpr); ok && unary.Op == token.AND {
			if literal, ok := unary.X.(*ast.CompositeLit); ok && ident(literal.Type, "Refused") {
				allowed = true
			}
		}
		if !allowed {
			badReturn = true
		}
		outerReturns++
		return false
	})
	if badReturn || outerReturns < 2 {
		return nil, fail("unsupported outer refusal returns")
	}
	// The continuing visitor clears found after every ordinary refusal. Selecting
	// the module fallback here would report it even when an ordinary refusal won.
	// The driver selects deferred after checking whether the scan recorded any.
	var body []ast.Stmt
	for _, statement := range clone.Body.List {
		conditional, ok := statement.(*ast.IfStmt)
		if ok &&
			conditional.Init == nil &&
			conditional.Else == nil &&
			printed(conditional.Cond) == "found == nil" &&
			len(conditional.Body.List) == 1 &&
			printed(conditional.Body.List[0]) == "found = lowering.refusal.deferred" {
			continue
		}
		body = append(body, statement)
	}
	clone.Body.List = body
	collectReturns(clone.Body)
	clone.Body.List = append(clone.Body.List, &ast.ReturnStmt{Results: []ast.Expr{ast.NewIdent("nil")}})
	file.Decls = append(file.Decls, clone)
	var output bytes.Buffer
	if nodeError := format.Node(&output, fs, file); nodeError != nil {
		return nil, fail("cannot format: %v", nodeError)
	}
	return output.Bytes(), nil
}

func eraseWalks(block *ast.BlockStmt) {
	rewriteBlocks(block, func(statement ast.Stmt) []ast.Stmt {
		if expression, ok := statement.(*ast.ExprStmt); ok && ident(expression.X, "nil") {
			return nil
		}
		return []ast.Stmt{statement}
	})
}
func collectReturns(block *ast.BlockStmt) {
	rewriteBlocks(block, func(statement ast.Stmt) []ast.Stmt {
		if ret, ok := statement.(*ast.ReturnStmt); ok {
			return []ast.Stmt{&ast.ExprStmt{X: &ast.CallExpr{Fun: ast.NewIdent("latentRecord"), Args: ret.Results}}}
		}
		return []ast.Stmt{statement}
	})
}

// Only statement blocks are visited; nested function literals are separate scopes.
//
// Mutates: block is the clone's body or a block inside it, whose statements this rewrites in place, as the clone is
// built to be changed.
func rewriteBlocks(block *ast.BlockStmt, rewrite func(ast.Stmt) []ast.Stmt) {
	var list []ast.Stmt
	for _, statement := range block.List {
		ast.Inspect(statement, func(node ast.Node) bool {
			if _, ok := node.(*ast.FuncLit); ok {
				return false
			}
			if child, ok := node.(*ast.BlockStmt); ok {
				rewriteBlocks(child, rewrite)
				return false
			}
			return true
		})
		list = append(list, rewrite(statement)...)
	}
	block.List = list
}
