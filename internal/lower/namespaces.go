package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/internal/ir"
)

func namespaceStatements(declaration *ast.Node) []*ast.Node {
	body := declaration.AsModuleDeclaration().Body
	if body == nil {
		return nil
	}
	if body.Kind == ast.KindModuleDeclaration {
		return []*ast.Node{body}
	}
	return body.AsModuleBlock().Statements.Nodes
}

func namespaceRuntime(declaration *ast.Node) bool {
	// Ambient declarations describe host values, not executable namespace bodies.
	// The context flag includes nested declarations without their own declare token.
	if declaration.Flags&ast.NodeFlagsAmbient != 0 ||
		ast.HasSyntacticModifier(declaration, ast.ModifierFlagsAmbient) ||
		ast.GetSourceFileOfNode(declaration).IsDeclarationFile {
		return false
	}
	for _, member := range namespaceStatements(declaration) {
		switch member.Kind {
		case ast.KindInterfaceDeclaration, ast.KindTypeAliasDeclaration, ast.KindEmptyStatement:
		case ast.KindModuleDeclaration:
			if namespaceRuntime(member) {
				return true
			}
		default:
			return true
		}
	}
	return false
}

// Flatten scoped declarations, never names: the checker's symbols retain every namespace and
// private binding's identity. The qualified-only subset cannot observe a namespace object.
func namespaceDeclarations(statements []*ast.Node) []*ast.Node {
	result := []*ast.Node{}
	for _, statement := range statements {
		if statement.Kind == ast.KindModuleDeclaration {
			result = append(result, namespaceDeclarations(namespaceStatements(statement))...)
		} else {
			result = append(result, statement)
		}
	}
	return result
}

func (l *lowering) namespaceDeclaration(node *ast.Node) *ast.Node {
	symbol := l.symbol(node)
	if symbol == nil {
		return nil
	}
	for _, declaration := range symbol.Declarations {
		if declaration.Kind == ast.KindModuleDeclaration && ast.IsIdentifier(declaration.Name()) {
			return declaration
		}
	}
	return nil
}

func (l *lowering) namespaceMember(node *ast.Node) bool {
	module := false
	if node.Kind == ast.KindPropertyAccessExpression || node.Kind == ast.KindElementAccessExpression {
		module = l.moduleNamespace(node.Expression())
		if !module && l.namespaceDeclaration(node.Expression()) == nil {
			return false
		}
	}
	symbol := l.symbol(node)
	if symbol == nil {
		return false
	}
	for _, declaration := range symbol.Declarations {
		parent := declaration.Parent
		if declaration.Kind == ast.KindVariableDeclaration {
			parent = parent.Parent.Parent
		}
		if parent != nil && (parent.Kind == ast.KindModuleBlock || module && parent.Kind == ast.KindSourceFile) {
			return true
		}
	}
	return false
}

func (l *lowering) namespaceExpression(node *ast.Node) (ir.Expression, bool, error) {
	if len(l.namespaceValues) > 0 && ast.IsIdentifier(node) && !l.namespaceQualifiedReceiver(node) {
		// The name read as a value is its object (namespace_value.go); the refusal pass admitted it.
		if declaration := l.namespaceDeclaration(
			node,
		); declaration != nil && l.namespaceHasValue(declaration) && !l.namespaceMergedFunction(node) {
			return l.namespaceValueRead(declaration), true, nil
		}
	}
	declaration, namespaceEnumViewError := l.namespaceEnumView(node)
	if namespaceEnumViewError != nil {
		return nil, true, namespaceEnumViewError
	}
	if declaration != nil {
		local, found := l.localOf(node, l.symbol(declaration.Name()))
		if !found {
			return nil, true, l.notYet(node, "an enum read through its namespace without a lowered binding")
		}
		read, localReadError := l.localRead(node, local)
		return read, true, localReadError
	}
	if node.Kind != ast.KindPropertyAccessExpression && node.Kind != ast.KindElementAccessExpression ||
		!l.namespaceMember(node) {
		return nil, false, nil
	}
	if node.Kind == ast.KindElementAccessExpression {
		return nil, true, l.notYet(node, "a computed namespace member; use a qualified name")
	}
	if node.AsPropertyAccessExpression().QuestionDotToken != nil || node.Flags&ast.NodeFlagsOptionalChain != 0 {
		return nil, true, l.notYet(node, "an optional namespace read; use a qualified name after initialization")
	}
	if function, found := l.functions[l.symbol(node)]; found {
		if signatureTrapError := l.signatureTrap(node, l.symbol(node)); signatureTrapError != nil {
			return nil, true, signatureTrapError
		}
		value, functionValueError := l.functionValue(node, function)
		if functionValueError == nil {
			value = l.namespaceReadyValue(node, value)
		}
		return value, true, functionValueError
	}
	if local, found := l.local(node); found {
		read, localReadError := l.localRead(node, local)
		if localReadError != nil {
			return nil, true, localReadError
		}
		return l.namespaceReadyValue(node, read), true, nil
	}
	return nil, true, l.notYet(node, "a namespace member without a lowered binding")
}

func (l *lowering) namespaceValueNode(node *ast.Node) bool {
	if parent := node.Parent; parent != nil &&
		parent.Kind == ast.KindPropertyAccessExpression &&
		parent.Name() == node {
		return false
	}
	if !l.isExpression(node) || ast.IsDeclarationName(node) {
		return false
	}
	for parent := node.Parent; parent != nil; parent = parent.Parent {
		if ast.IsTypeNode(parent) ||
			parent.Kind == ast.KindImportDeclaration ||
			parent.Kind == ast.KindExportDeclaration {
			return false
		}
		if ast.IsStatement(parent) {
			break
		}
	}
	return true
}

func (l *lowering) namespaceRefusal(node *ast.Node) error {
	if moduleNamespaceRefusalError := l.moduleNamespaceRefusal(node); moduleNamespaceRefusalError != nil {
		return moduleNamespaceRefusalError
	}
	if node.Kind == ast.KindModuleDeclaration {
		if ambientDeclaration(node) || !ast.IsIdentifier(node.Name()) {
			// The ambient refusal owns declarations without runtime definitions.
			return nil
		}
		if node.Parent.Kind != ast.KindSourceFile &&
			node.Parent.Kind != ast.KindModuleBlock &&
			node.Parent.Kind != ast.KindModuleDeclaration {
			return l.notYet(node, "a namespace outside module scope")
		}
		symbol := l.symbol(node.Name())
		// Its own words before the reopened stop below: a read between two blocks sees an object Node
		// hasn't finished, which one object made at the first block couldn't be (namespace_value.go).
		if l.namespaceHasValue(node) && l.namespaceBlocks(node) > 1 {
			return l.notYet(node, "a namespace merged across blocks used as a value")
		}
		for _, declaration := range symbol.Declarations {
			if declaration == node ||
				declaration.Kind == ast.KindInterfaceDeclaration ||
				declaration.Kind == ast.KindTypeAliasDeclaration {
				continue
			}
			if declaration.Kind == ast.KindFunctionDeclaration && declaration.Parent == node.Parent {
				if namespaceOwnThis(declaration) {
					return &Refused{
						Where: l.program.Where(declaration),
						What:  "this in a callable namespace function; qualified and detached calls have different receivers",
						Fix:   "pass the state explicitly",
					}
				}
				for _, parameter := range declaration.Parameters() {
					if parameter.Name().Text() == "this" {
						return l.notYet(
							parameter,
							"an explicit callable-namespace this parameter; pass state explicitly",
						)
					}
				}
				continue
			}
			return l.notYet(
				node,
				"a reopened namespace or namespace merged with a runtime value; put the declarations in one namespace or use a module",
			)
		}
		for _, member := range namespaceStatements(node) {
			if l.namespaceMergedFunction(node.Name()) && ast.HasSyntacticModifier(member, ast.ModifierFlagsExport) {
				if member.Kind == ast.KindVariableStatement {
					for _, variable := range member.AsVariableStatement().DeclarationList.AsVariableDeclarationList().Declarations.Nodes {
						if variable.Name() != nil && callableNamespaceIntrinsic(variable.Name().Text()) {
							return l.notYet(variable, "a callable namespace export colliding with a function intrinsic")
						}
					}
				} else if member.Name() != nil && callableNamespaceIntrinsic(member.Name().Text()) {
					return l.notYet(member, "a callable namespace export colliding with a function intrinsic")
				}
			}
			switch member.Kind {
			case ast.KindInterfaceDeclaration, ast.KindTypeAliasDeclaration, ast.KindEmptyStatement, ast.KindModuleDeclaration, ast.KindClassDeclaration, ast.KindEnumDeclaration:
			case ast.KindExpressionStatement, ast.KindBlock, ast.KindIfStatement, ast.KindForStatement, ast.KindWhileStatement, ast.KindDoStatement, ast.KindForOfStatement, ast.KindSwitchStatement:
				// Statement lowering keeps module evaluation order. Calls still pass preflight.
			case ast.KindFunctionDeclaration:
				if namespaceOwnThis(member) {
					return &Refused{
						Where: l.program.Where(member),
						What:  "this in a namespace function; a qualified call and a detached call have different receivers",
						Fix:   "pass the state as an explicit parameter instead of using this",
					}
				}
				for _, parameter := range member.Parameters() {
					if parameter.Name().Kind == ast.KindThisKeyword || parameter.Name().Text() == "this" {
						return l.notYet(
							parameter,
							"an explicit namespace-function this parameter; pass state explicitly",
						)
					}
				}
			case ast.KindVariableStatement:
				list := member.AsVariableStatement().DeclarationList
				for _, variable := range list.AsVariableDeclarationList().Declarations.Nodes {
					if !ast.IsIdentifier(variable.Name()) &&
						(list.Flags&ast.NodeFlagsBlockScoped != 0 || !namespaceObjectBindings(variable.Name())) {
						return l.notYet(variable, "destructuring inside a namespace; use plain singleton bindings")
					}
				}
			default:
				return l.notYet(member, "an unsupported namespace statement or declaration")
			}
		}
	}
	if node.Kind == ast.KindVariableDeclarationList &&
		node.Flags&ast.NodeFlagsBlockScoped == 0 &&
		!namespaceVariable(node) {
		for parent := node.Parent; parent != nil; parent = parent.Parent {
			if ast.IsFunctionLike(parent) {
				break
			}
			if parent.Kind == ast.KindModuleBlock {
				return l.notYet(
					node,
					"var inside namespace control flow; direct singleton var is hoisted, block var is not yet modeled",
				)
			}
		}
	}
	if l.namespaceValueNode(node) && l.namespaceDeclaration(node) != nil {
		parent := node.Parent
		if l.namespaceMergedFunction(node) {
			if l.callableNamespaceUse(node) {
				return nil
			}
			return l.notYet(
				node,
				"observing a callable namespace object; only direct calls, fixed qualified members, typeof and canonical function identity are represented",
			)
		}
		if parent == nil ||
			parent.Kind != ast.KindPropertyAccessExpression ||
			parent.AsPropertyAccessExpression().Expression != node {
			if namespaceValueAdmissionError := l.namespaceValueAdmission(
				node,
				l.namespaceDeclaration(node),
			); namespaceValueAdmissionError != nil {
				return namespaceValueAdmissionError
			}
		}
	}
	if namespaceValueUseError := l.namespaceValueUse(node); namespaceValueUseError != nil {
		return namespaceValueUseError
	}
	if l.isExpression(node) && l.namespaceMember(node) {
		// Every write, not only an assignment's left side: a destructuring write ([N.f] = [g],
		// ({ f: N.f } = o)), a for-of or for-in head, a parenthesized or type-asserted target
		// ((N.f as F) = g) and delete N.f replace or remove the export as N.f = g does, while a qualified
		// call stays a direct call to the original (Language's attacks on #8n7eet3, Compiler's rows).
		if writtenTarget(node) {
			if node.Kind == ast.KindPropertyAccessExpression || node.Kind == ast.KindElementAccessExpression {
				symbol := l.symbol(node)
				mutable := false
				for _, declaration := range symbol.Declarations {
					if declaration.Kind == ast.KindVariableDeclaration &&
						declaration.Parent.Flags&ast.NodeFlagsConst == 0 {
						mutable = true
					}
				}
				if !mutable {
					return l.notYet(
						node,
						"replacing a namespace export; exported functions and constants have fixed identity",
					)
				}
			}
		}
	}
	return nil
}

func init() { refusalRules.register(2100, "namespaceRefusal", (*lowering).namespaceRefusal) }

// Follow statically known callees before executing a module statement. An unresolved
// edge keeps namespace reads checked at runtime; it is never proof of no effects.
func (l *lowering) namespaceInitialization(modules []*ast.SourceFile) error {
	l.noteNamespaceValues(modules)
	initialized := map[*ast.Node]bool{}
	graph := namespaceCallGraph{lowering: l, functions: map[*ast.Node]*namespaceCallNode{}}
	checkCall := func(target *ast.Node) error {
		// The reach set is a map, so the declaration named is the earliest by source position, file
		// then offset, and the stop is the same on every run (#88389y1).
		var first *ast.Node
		reach := graph.reach(target)
		for declaration := range reach {
			if !initialized[declaration] && (first == nil || namespaceDeclaredBefore(declaration, first)) {
				first = declaration
			}
		}
		if first == nil {
			return nil
		}
		if first.Kind == ast.KindEnumDeclaration {
			return l.notYet(
				reach[first],
				"reading an enum before its runtime initialization; move the call after the enum declaration",
			)
		}
		return l.notYet(
			reach[first],
			"a namespace read before runtime initialization, directly or through a reachable call; move that read or call after the namespace declaration",
		)
	}
	var visit func(*ast.Node) error
	visit = func(node *ast.Node) error {
		if node == nil || ast.IsTypeNode(node) || ast.IsFunctionLike(node) {
			return nil
		}
		if branch := l.literalCallableBranch(node); branch != nil {
			return visit(branch)
		}
		if ast.IsClassLike(node) {
			for _, clause := range nodesOf(node.ClassLikeData().HeritageClauses) {
				if clause.AsHeritageClause().Token == ast.KindExtendsKeyword {
					for _, element := range clause.AsHeritageClause().Types.Nodes {
						if visitError := visit(element.AsExpressionWithTypeArguments().Expression); visitError != nil {
							return visitError
						}
					}
				}
			}
			// Instance fields and constructor bodies execute at new, not at the
			// declaration. Unknown construction keeps the checks in those bodies.
			for _, member := range node.ClassLikeData().Members.Nodes {
				if ast.HasStaticModifier(member) || member.Kind == ast.KindClassStaticBlockDeclaration {
					if visitError := visit(member); visitError != nil {
						return visitError
					}
				}
			}
			return nil
		}
		if node.Kind == ast.KindModuleDeclaration {
			for _, statement := range namespaceStatements(node) {
				if visitError := visit(statement); visitError != nil {
					return visitError
				}
			}
			initialized[node] = true
			return nil
		}
		// The enum object exists while its own member assignments execute.
		if node.Kind == ast.KindEnumDeclaration {
			initialized[node] = true
		}
		if l.namespaceValueNode(node) {
			if declaration := l.namespaceRuntimeEnum(node); declaration != nil && !initialized[declaration] {
				return l.notYet(
					node,
					"reading an enum before its runtime initialization; move the call after the enum declaration",
				)
			}
			if declaration := l.namespaceDeclaration(
				node,
			); declaration != nil && namespaceRuntime(declaration) && !initialized[declaration] {
				return l.notYet(
					node,
					"a namespace read before runtime initialization, directly or through a reachable call; move that read or call after the namespace declaration",
				)
			}
		}
		if node.Kind == ast.KindCallExpression || node.Kind == ast.KindNewExpression {
			if target := l.namespaceCallable(node.Expression()); target != nil {
				if checkCallError := checkCall(target); checkCallError != nil {
					return checkCallError
				}
			}
			// Library operations may invoke callbacks. A known callback participates in
			// the same graph; unknown values retain checks in their eventual bodies.
			for _, argument := range node.Arguments() {
				if target := l.namespaceCallable(argument); target != nil {
					if checkCallError := checkCall(target); checkCallError != nil {
						return checkCallError
					}
				}
			}
		}
		var found error
		node.ForEachChild(func(child *ast.Node) bool { found = visit(child); return found != nil })
		if node.Kind == ast.KindEnumDeclaration {
			initialized[node] = true
		}
		return found
	}
	for _, module := range modules {
		for _, statement := range module.Statements.Nodes {
			if visitError := visit(statement); visitError != nil {
				return visitError
			}
		}
	}
	return nil
}

// Mutable aliases, parameters and virtual methods are unresolved edges. Only
// direct functions and immutable initializer chains identify a single body.
func (l *lowering) namespaceCallable(callee *ast.Node) *ast.Node {
	seen := map[*ast.Symbol]bool{}
	for callee != nil {
		callee = ast.SkipParentheses(callee)
		if branch := l.literalCallableBranch(callee); branch != nil {
			callee = branch
			continue
		}
		if callee.Kind == ast.KindArrowFunction || callee.Kind == ast.KindFunctionExpression {
			return callee
		}
		symbol := l.symbol(callee)
		if symbol == nil || seen[symbol] || symbol.ValueDeclaration == nil {
			return nil
		}
		seen[symbol] = true
		declaration := symbol.ValueDeclaration
		switch declaration.Kind {
		case ast.KindClassDeclaration:
			return declaration
		case ast.KindFunctionDeclaration:
			if declaration.Body() != nil {
				return declaration
			}
			return nil
		case ast.KindVariableDeclaration:
			if declaration.Parent.Flags&ast.NodeFlagsConst == 0 {
				return nil
			}
			callee = declaration.Initializer()
		case ast.KindPropertyAssignment:
			if !l.checker.IsReadonlySymbol(symbol) {
				return nil
			}
			callee = declaration.Initializer()
		default:
			return nil
		}
	}
	return nil
}

// A generated boolean starts false before module evaluation and becomes true
// only after the namespace body completes. Checks use ordinary IR and the
// namespace-property TypeError, rather than reading native zero export storage.
func (l *lowering) namespaceReadyLocal(declaration *ast.Node) int {
	symbol := l.symbol(declaration.Name())
	if local, found := l.locals[symbol]; found {
		return local
	}
	if l.locals == nil {
		l.locals = map[*ast.Symbol]int{}
	}
	local := len(l.result.Locals)
	l.locals[symbol] = local
	l.result.Locals = append(
		l.result.Locals,
		ir.Local{Name: declaration.Name().Text(), Type: ir.Boolean, Global: true, Function: -1},
	)
	l.forwarderValues = append(l.forwarderValues, ir.Declare{Local: local, Value: ir.BooleanConstant{Value: false}})
	return local
}

func (l *lowering) namespaceReadyReads(node *ast.Node, writing bool) []ir.Expression {
	checks := []ir.Expression{}
	for node != nil && ast.SkipParentheses(node).Kind == ast.KindPropertyAccessExpression {
		node = ast.SkipParentheses(node)
		member := node.Name().Text()
		setting := writing
		writing = false
		node = ast.SkipParentheses(node.Expression())
		if declaration := l.namespaceDeclaration(node); declaration != nil && namespaceRuntime(declaration) {
			message := "TypeError: Cannot read properties of undefined (reading '" + member + "')"
			if setting {
				message = "TypeError: Cannot set properties of undefined (setting '" + member + "')"
			}
			// The outer container is read first in Outer.Inner.member.
			checks = append([]ir.Expression{l.namespaceReadyCheck(declaration, message)}, checks...)
		}
	}
	return checks
}

// namespaceReadyCheck stops with message unless the namespace's block has run.
func (l *lowering) namespaceReadyCheck(declaration *ast.Node, message string) ir.Expression {
	b := l.libraryArrayBuilder([]ir.Expression{ir.Read{Local: l.namespaceReadyLocal(declaration), Of: ir.Boolean}})
	b.body = append(b.body, ir.If{
		Condition: ir.Unary{Operator: ir.Not, Operand: b.read(b.parameters[0])},
		Then:      []ir.Statement{ir.Panic{Message: ir.StringConstant{Index: l.constant(message)}}},
	})
	return b.finish("namespace_ready", ir.BooleanConstant{Value: true})
}

func (l *lowering) namespaceReadyValue(node *ast.Node, value ir.Expression) ir.Expression {
	checks := l.namespaceReadyReads(node, false)
	if len(checks) == 0 {
		return value
	}
	b := l.libraryArrayBuilder(append(checks, value))
	return b.finish("namespace_read", b.read(b.parameters[len(checks)]))
}

// Run readiness before evaluating the call. Keep the call itself intact so its
// counted dispatch, spread layout and argument fitting remain at the existing boundary.
func (l *lowering) namespaceReadyCall(node *ast.Node, value ir.Expression) ir.Expression {
	checks := l.namespaceReadyReads(node, false)
	if len(checks) == 0 {
		return value
	}
	body := make([]ir.Statement, 0, len(checks)+1)
	for _, check := range checks {
		body = append(body, ir.Evaluate{Value: check})
	}
	if value.Type() == 0 {
		body = append(body, ir.Evaluate{Value: value})
		value = ir.Undefined{}
	}
	return ir.Effects{Body: body, Result: value}
}

// namespaceVariable identifies direct singleton storage, excluding function-local var.
func namespaceVariable(list *ast.Node) bool {
	return list.Parent != nil && list.Parent.Parent != nil && list.Parent.Parent.Kind == ast.KindModuleBlock
}

func (l *lowering) namespaceBody(node *ast.Node) ([]ir.Statement, error) {
	hoisted := []ir.Statement{}
	seen := map[int]bool{}
	for _, statement := range namespaceStatements(node) {
		if statement.Kind != ast.KindVariableStatement {
			continue
		}
		list := statement.AsVariableStatement().DeclarationList
		if list.Flags&ast.NodeFlagsBlockScoped != 0 {
			continue
		}
		for _, declaration := range list.AsVariableDeclarationList().Declarations.Nodes {
			names := []*ast.Node{declaration.Name()}
			if !ast.IsIdentifier(declaration.Name()) {
				if !namespaceObjectBindings(declaration.Name()) {
					return nil, l.notYet(
						declaration.Name(),
						"destructuring inside a namespace; only flat object var bindings are hoisted",
					)
				}
				names = nil
				for _, binding := range declaration.Name().AsBindingPattern().Elements.Nodes {
					names = append(names, binding.Name())
				}
			}
			for _, name := range names {
				local, declareLocalError := l.declareLocal(name)
				if declareLocalError != nil {
					return nil, declareLocalError
				}
				if seen[local] {
					continue
				}
				seen[local] = true
				var value ir.Expression
				if l.includesUndefined(l.checker.GetTypeAtLocation(name)) {
					value = fit(ir.Undefined{Of: l.result.Locals[local].Type}, l.result.Locals[local].Type)
				}
				hoisted = append(hoisted, ir.Declare{Local: local, Value: value})
			}
		}
	}
	// The object is made first, as the block's functions already exist (namespace_value.go).
	container, namespaceContainerStatementsError := l.namespaceContainerStatements(node)
	if namespaceContainerStatementsError != nil {
		return nil, namespaceContainerStatementsError
	}
	body, statementsError := l.statements(namespaceStatements(node))
	if statementsError != nil {
		return nil, statementsError
	}
	if namespaceRuntime(node) {
		body = append(body, ir.Assign{Local: l.namespaceReadyLocal(node), Value: ir.BooleanConstant{Value: true}})
	}
	return append(append(container, hoisted...), body...), nil
}

// The parser's factory destructuring declares symbols on the renamed identifiers,
// not on the ObjectBindingPattern. Other binding forms retain their own NotYet.
func namespaceObjectBindings(pattern *ast.Node) bool {
	if pattern.Kind != ast.KindObjectBindingPattern {
		return false
	}
	for _, binding := range pattern.AsBindingPattern().Elements.Nodes {
		declared := binding.AsBindingElement()
		if !ast.IsIdentifier(binding.Name()) || declared.Initializer != nil || declared.DotDotDotToken != nil {
			return false
		}
		if declared.PropertyName != nil &&
			!ast.IsIdentifier(declared.PropertyName) &&
			declared.PropertyName.Kind != ast.KindStringLiteral {
			return false
		}
	}
	return true
}

func (l *lowering) namespaceReadyStatements(node *ast.Node, writing bool) []ir.Statement {
	statements := []ir.Statement{}
	for _, check := range l.namespaceReadyReads(node, writing) {
		statements = append(statements, ir.Evaluate{Value: check})
	}
	return statements
}

// namespaceDeclaredBefore orders declarations by where they're written: file name, then offset.
func namespaceDeclaredBefore(a, b *ast.Node) bool {
	fileA, fileB := ast.GetSourceFileOfNode(a).FileName(), ast.GetSourceFileOfNode(b).FileName()
	if fileA != fileB {
		return fileA < fileB
	}
	return a.Pos() < b.Pos()
}
