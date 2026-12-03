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

func (lowering *lowering) namespaceDeclaration(node *ast.Node) *ast.Node {
	symbol := lowering.symbol(node)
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

func (lowering *lowering) namespaceMember(node *ast.Node) bool {
	module := false
	if node.Kind == ast.KindPropertyAccessExpression || node.Kind == ast.KindElementAccessExpression {
		module = lowering.moduleNamespace(node.Expression())
		if !module && lowering.namespaceDeclaration(node.Expression()) == nil {
			return false
		}
	}
	symbol := lowering.symbol(node)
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

func (lowering *lowering) namespaceExpression(node *ast.Node) (ir.Expression, bool, error) {
	if len(lowering.namespaceValues) > 0 && ast.IsIdentifier(node) && !lowering.namespaceQualifiedReceiver(node) {
		// The name read as a value is its object (namespace_value.go); the refusal pass admitted it.
		if declaration := lowering.namespaceDeclaration(
			node,
		); declaration != nil && lowering.namespaceHasValue(declaration) && !lowering.namespaceMergedFunction(node) {
			return lowering.namespaceValueRead(declaration), true, nil
		}
	}
	declaration, namespaceEnumViewError := lowering.namespaceEnumView(node)
	if namespaceEnumViewError != nil {
		return nil, true, namespaceEnumViewError
	}
	if declaration != nil {
		local, found := lowering.localOf(node, lowering.symbol(declaration.Name()))
		if !found {
			return nil, true, lowering.notYet(node, "an enum read through its namespace without a lowered binding")
		}
		read, localReadError := lowering.localRead(node, local)
		return read, true, localReadError
	}
	if node.Kind != ast.KindPropertyAccessExpression && node.Kind != ast.KindElementAccessExpression ||
		!lowering.namespaceMember(node) {
		return nil, false, nil
	}
	if node.Kind == ast.KindElementAccessExpression {
		return nil, true, lowering.notYet(node, "a computed namespace member; use a qualified name")
	}
	if node.AsPropertyAccessExpression().QuestionDotToken != nil || node.Flags&ast.NodeFlagsOptionalChain != 0 {
		return nil, true, lowering.notYet(node, "an optional namespace read; use a qualified name after initialization")
	}
	if function, found := lowering.functions[lowering.symbol(node)]; found {
		if signatureTrapError := lowering.signatureTrap(node, lowering.symbol(node)); signatureTrapError != nil {
			return nil, true, signatureTrapError
		}
		value, functionValueError := lowering.functionValue(node, function)
		if functionValueError == nil {
			value = lowering.namespaceReadyValue(node, value)
		}
		return value, true, functionValueError
	}
	if local, found := lowering.local(node); found {
		read, localReadError := lowering.localRead(node, local)
		if localReadError != nil {
			return nil, true, localReadError
		}
		return lowering.namespaceReadyValue(node, read), true, nil
	}
	return nil, true, lowering.notYet(node, "a namespace member without a lowered binding")
}

func (lowering *lowering) namespaceValueNode(node *ast.Node) bool {
	if parent := node.Parent; parent != nil &&
		parent.Kind == ast.KindPropertyAccessExpression &&
		parent.Name() == node {
		return false
	}
	if !lowering.isExpression(node) || ast.IsDeclarationName(node) {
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

func (lowering *lowering) namespaceRefusal(node *ast.Node) error {
	if moduleNamespaceRefusalError := lowering.moduleNamespaceRefusal(node); moduleNamespaceRefusalError != nil {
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
			return lowering.notYet(node, "a namespace outside module scope")
		}
		symbol := lowering.symbol(node.Name())
		// Its own words before the reopened stop below: a read between two blocks sees an object Node
		// hasn't finished, which one object made at the first block couldn't be (namespace_value.go).
		if lowering.namespaceHasValue(node) && lowering.namespaceBlocks(node) > 1 {
			return lowering.notYet(node, "a namespace merged across blocks used as a value")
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
						Where: lowering.program.Where(declaration),
						What:  "this in a callable namespace function; qualified and detached calls have different receivers",
						Fix:   "pass the state explicitly",
					}
				}
				for _, parameter := range declaration.Parameters() {
					if parameter.Name().Text() == "this" {
						return lowering.notYet(
							parameter,
							"an explicit callable-namespace this parameter; pass state explicitly",
						)
					}
				}
				continue
			}
			return lowering.notYet(
				node,
				"a reopened namespace or namespace merged with a runtime value; put the declarations in one namespace or use a module",
			)
		}
		for _, member := range namespaceStatements(node) {
			if lowering.namespaceMergedFunction(node.Name()) &&
				ast.HasSyntacticModifier(member, ast.ModifierFlagsExport) {
				if member.Kind == ast.KindVariableStatement {
					for _, variable := range member.AsVariableStatement().DeclarationList.AsVariableDeclarationList().Declarations.Nodes {
						if variable.Name() != nil && callableNamespaceIntrinsic(variable.Name().Text()) {
							return lowering.notYet(
								variable,
								"a callable namespace export colliding with a function intrinsic",
							)
						}
					}
				} else if member.Name() != nil && callableNamespaceIntrinsic(member.Name().Text()) {
					return lowering.notYet(member, "a callable namespace export colliding with a function intrinsic")
				}
			}
			switch member.Kind {
			case ast.KindInterfaceDeclaration, ast.KindTypeAliasDeclaration, ast.KindEmptyStatement, ast.KindModuleDeclaration, ast.KindClassDeclaration, ast.KindEnumDeclaration:
			case ast.KindExpressionStatement, ast.KindBlock, ast.KindIfStatement, ast.KindForStatement, ast.KindWhileStatement, ast.KindDoStatement, ast.KindForOfStatement, ast.KindSwitchStatement:
				// Statement lowering keeps module evaluation order. Calls still pass preflight.
			case ast.KindFunctionDeclaration:
				if namespaceOwnThis(member) {
					return &Refused{
						Where: lowering.program.Where(member),
						What:  "this in a namespace function; a qualified call and a detached call have different receivers",
						Fix:   "pass the state as an explicit parameter instead of using this",
					}
				}
				for _, parameter := range member.Parameters() {
					if parameter.Name().Kind == ast.KindThisKeyword || parameter.Name().Text() == "this" {
						return lowering.notYet(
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
						return lowering.notYet(
							variable,
							"destructuring inside a namespace; use plain singleton bindings",
						)
					}
				}
			default:
				return lowering.notYet(member, "an unsupported namespace statement or declaration")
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
				return lowering.notYet(
					node,
					"var inside namespace control flow; direct singleton var is hoisted, block var is not yet modeled",
				)
			}
		}
	}
	if lowering.namespaceValueNode(node) && lowering.namespaceDeclaration(node) != nil {
		parent := node.Parent
		if lowering.namespaceMergedFunction(node) {
			if lowering.callableNamespaceUse(node) {
				return nil
			}
			return lowering.notYet(
				node,
				"observing a callable namespace object; only direct calls, fixed qualified members, typeof and canonical function identity are represented",
			)
		}
		if parent == nil ||
			parent.Kind != ast.KindPropertyAccessExpression ||
			parent.AsPropertyAccessExpression().Expression != node {
			if namespaceValueAdmissionError := lowering.namespaceValueAdmission(
				node,
				lowering.namespaceDeclaration(node),
			); namespaceValueAdmissionError != nil {
				return namespaceValueAdmissionError
			}
		}
	}
	if namespaceValueUseError := lowering.namespaceValueUse(node); namespaceValueUseError != nil {
		return namespaceValueUseError
	}
	if lowering.isExpression(node) && lowering.namespaceMember(node) {
		// Every write, not only an assignment's left side: a destructuring write ([N.f] = [g],
		// ({ f: N.f } = o)), a for-of or for-in head, a parenthesized or type-asserted target
		// ((N.f as F) = g) and delete N.f replace or remove the export as N.f = g does, while a qualified
		// call stays a direct call to the original (Language's attacks on #8n7eet3, Compiler's rows).
		if writtenTarget(node) {
			if node.Kind == ast.KindPropertyAccessExpression || node.Kind == ast.KindElementAccessExpression {
				symbol := lowering.symbol(node)
				mutable := false
				for _, declaration := range symbol.Declarations {
					if declaration.Kind == ast.KindVariableDeclaration &&
						declaration.Parent.Flags&ast.NodeFlagsConst == 0 {
						mutable = true
					}
				}
				if !mutable {
					return lowering.notYet(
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
func (lowering *lowering) namespaceInitialization(modules []*ast.SourceFile) error {
	lowering.noteNamespaceValues(modules)
	initialized := map[*ast.Node]bool{}
	graph := namespaceCallGraph{lowering: lowering, functions: map[*ast.Node]*namespaceCallNode{}}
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
			return lowering.notYet(
				reach[first],
				"reading an enum before its runtime initialization; move the call after the enum declaration",
			)
		}
		return lowering.notYet(
			reach[first],
			"a namespace read before runtime initialization, directly or through a reachable call; move that read or call after the namespace declaration",
		)
	}
	var visit func(*ast.Node) error
	visit = func(node *ast.Node) error {
		if node == nil || ast.IsTypeNode(node) || ast.IsFunctionLike(node) {
			return nil
		}
		if branch := lowering.literalCallableBranch(node); branch != nil {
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
		if lowering.namespaceValueNode(node) {
			if declaration := lowering.namespaceRuntimeEnum(node); declaration != nil && !initialized[declaration] {
				return lowering.notYet(
					node,
					"reading an enum before its runtime initialization; move the call after the enum declaration",
				)
			}
			if declaration := lowering.namespaceDeclaration(
				node,
			); declaration != nil && namespaceRuntime(declaration) && !initialized[declaration] {
				return lowering.notYet(
					node,
					"a namespace read before runtime initialization, directly or through a reachable call; move that read or call after the namespace declaration",
				)
			}
		}
		if node.Kind == ast.KindCallExpression || node.Kind == ast.KindNewExpression {
			if target := lowering.namespaceCallable(node.Expression()); target != nil {
				if checkCallError := checkCall(target); checkCallError != nil {
					return checkCallError
				}
			}
			// Library operations may invoke callbacks. A known callback participates in
			// the same graph; unknown values retain checks in their eventual bodies.
			for _, argument := range node.Arguments() {
				if target := lowering.namespaceCallable(argument); target != nil {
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
func (lowering *lowering) namespaceCallable(callee *ast.Node) *ast.Node {
	seen := map[*ast.Symbol]bool{}
	current := callee
	for current != nil {
		current = ast.SkipParentheses(current)
		if branch := lowering.literalCallableBranch(current); branch != nil {
			current = branch
			continue
		}
		if current.Kind == ast.KindArrowFunction || current.Kind == ast.KindFunctionExpression {
			return current
		}
		symbol := lowering.symbol(current)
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
			current = declaration.Initializer()
		case ast.KindPropertyAssignment:
			if !lowering.checker.IsReadonlySymbol(symbol) {
				return nil
			}
			current = declaration.Initializer()
		default:
			return nil
		}
	}
	return nil
}

// A generated boolean starts false before module evaluation and becomes true
// only after the namespace body completes. Checks use ordinary IR and the
// namespace-property TypeError, rather than reading native zero export storage.
func (lowering *lowering) namespaceReadyLocal(declaration *ast.Node) int {
	symbol := lowering.symbol(declaration.Name())
	if local, found := lowering.locals[symbol]; found {
		return local
	}
	if lowering.locals == nil {
		lowering.locals = map[*ast.Symbol]int{}
	}
	local := len(lowering.result.Locals)
	lowering.locals[symbol] = local
	lowering.result.Locals = append(
		lowering.result.Locals,
		ir.Local{Name: declaration.Name().Text(), Type: ir.Boolean, Global: true, Function: -1},
	)
	lowering.forwarderValues = append(
		lowering.forwarderValues,
		ir.Declare{Local: local, Value: ir.BooleanConstant{Value: false}},
	)
	return local
}

func (lowering *lowering) namespaceReadyReads(node *ast.Node, writing bool) []ir.Expression {
	checks := []ir.Expression{}
	// Only the outermost member is written; every namespace under it is read.
	written := writing
	access := node
	for access != nil && ast.SkipParentheses(access).Kind == ast.KindPropertyAccessExpression {
		access = ast.SkipParentheses(access)
		member := access.Name().Text()
		setting := written
		written = false
		access = ast.SkipParentheses(access.Expression())
		if declaration := lowering.namespaceDeclaration(access); declaration != nil && namespaceRuntime(declaration) {
			message := "TypeError: Cannot read properties of undefined (reading '" + member + "')"
			if setting {
				message = "TypeError: Cannot set properties of undefined (setting '" + member + "')"
			}
			// The outer container is read first in Outer.Inner.member.
			checks = append([]ir.Expression{lowering.namespaceReadyCheck(declaration, message)}, checks...)
		}
	}
	return checks
}

// namespaceReadyCheck stops with message unless the namespace's block has run.
func (lowering *lowering) namespaceReadyCheck(declaration *ast.Node, message string) ir.Expression {
	builder := lowering.libraryArrayBuilder(
		[]ir.Expression{ir.Read{Local: lowering.namespaceReadyLocal(declaration), Of: ir.Boolean}},
	)
	builder.body = append(builder.body, ir.If{
		Condition: ir.Unary{Operator: ir.Not, Operand: builder.read(builder.parameters[0])},
		Then:      []ir.Statement{ir.Panic{Message: ir.StringConstant{Index: lowering.constant(message)}}},
	})
	return builder.finish("namespace_ready", ir.BooleanConstant{Value: true})
}

func (lowering *lowering) namespaceReadyValue(node *ast.Node, value ir.Expression) ir.Expression {
	checks := lowering.namespaceReadyReads(node, false)
	if len(checks) == 0 {
		return value
	}
	builder := lowering.libraryArrayBuilder(append(checks, value))
	return builder.finish("namespace_read", builder.read(builder.parameters[len(checks)]))
}

// Run readiness before evaluating the call. Keep the call itself intact so its
// counted dispatch, spread layout and argument fitting remain at the existing boundary.
func (lowering *lowering) namespaceReadyCall(node *ast.Node, value ir.Expression) ir.Expression {
	checks := lowering.namespaceReadyReads(node, false)
	if len(checks) == 0 {
		return value
	}
	body := make([]ir.Statement, 0, len(checks)+1)
	for _, check := range checks {
		body = append(body, ir.Evaluate{Value: check})
	}
	result := value
	if value.Type() == 0 {
		body = append(body, ir.Evaluate{Value: value})
		result = ir.Undefined{}
	}
	return ir.Effects{Body: body, Result: result}
}

// namespaceVariable identifies direct singleton storage, excluding function-local var.
func namespaceVariable(list *ast.Node) bool {
	return list.Parent != nil && list.Parent.Parent != nil && list.Parent.Parent.Kind == ast.KindModuleBlock
}

func (lowering *lowering) namespaceBody(node *ast.Node) ([]ir.Statement, error) {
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
					return nil, lowering.notYet(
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
				local, declareLocalError := lowering.declareLocal(name)
				if declareLocalError != nil {
					return nil, declareLocalError
				}
				if seen[local] {
					continue
				}
				seen[local] = true
				var value ir.Expression
				if lowering.includesUndefined(lowering.checker.GetTypeAtLocation(name)) {
					value = fit(
						ir.Undefined{Of: lowering.result.Locals[local].Type},
						lowering.result.Locals[local].Type,
					)
				}
				hoisted = append(hoisted, ir.Declare{Local: local, Value: value})
			}
		}
	}
	// The object is made first, as the block's functions already exist (namespace_value.go).
	container, namespaceContainerStatementsError := lowering.namespaceContainerStatements(node)
	if namespaceContainerStatementsError != nil {
		return nil, namespaceContainerStatementsError
	}
	body, statementsError := lowering.statements(namespaceStatements(node))
	if statementsError != nil {
		return nil, statementsError
	}
	if namespaceRuntime(node) {
		body = append(
			body,
			ir.Assign{Local: lowering.namespaceReadyLocal(node), Value: ir.BooleanConstant{Value: true}},
		)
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

func (lowering *lowering) namespaceReadyStatements(node *ast.Node, writing bool) []ir.Statement {
	statements := []ir.Statement{}
	for _, check := range lowering.namespaceReadyReads(node, writing) {
		statements = append(statements, ir.Evaluate{Value: check})
	}
	return statements
}

// namespaceDeclaredBefore orders declarations by where they're written: file name, then offset.
func namespaceDeclaredBefore(left, right *ast.Node) bool {
	fileA, fileB := ast.GetSourceFileOfNode(left).FileName(), ast.GetSourceFileOfNode(right).FileName()
	if fileA != fileB {
		return fileA < fileB
	}
	return left.Pos() < right.Pos()
}
