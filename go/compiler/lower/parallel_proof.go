package lower

import (
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/load"
)

const parallelMoveFix = "make the whole reachable value readonly and bind captures with const; moving mutable values into tasks belongs to concurrency part 2 (#p286ycm)"

type parallelProof struct {
	lowering           *lowering
	active, checked    map[*ast.Node]bool
	shareableFunctions map[*ast.Node]bool
	globals            []*ast.Node
}

func (proof *parallelProof) effect(where *ast.Node, chain []string, what string) error {
	return &Refused{
		Where: proof.lowering.program.Where(where),
		What:  "parallelMap work writes state another task can reach: " + strings.Join(chain, " -> ") + " " + what,
		Fix:   "keep work and everything it calls pure; write only task locals and fresh objects",
	}
}

func parallelInside(declaration, function *ast.Node) bool {
	for node := declaration; node != nil; node = node.Parent {
		if node == function {
			return true
		}
	}
	return false
}

func (proof *parallelProof) declaration(node *ast.Node) *ast.Node {
	if symbol := proof.symbol(node); symbol != nil && len(symbol.Declarations()) == 1 {
		return symbol.Declarations()[0]
	}
	return nil
}

// Mutates: visited is the walk's set of names followed, shared with every call the walk makes, so a cycle of names
// ends.
func (proof *parallelProof) functionValue(node *ast.Node, visited map[*ast.Symbol]bool) *ast.Node {
	bare := ast.SkipParentheses(node)
	if ast.IsFunctionLike(bare) && bare.Body() != nil {
		return bare
	}
	if !ast.IsIdentifier(bare) {
		return nil
	}
	symbol := proof.symbol(bare)
	if symbol == nil || visited[symbol] {
		return nil
	}
	visited[symbol] = true
	declaration := proof.declaration(bare)
	if declaration == nil {
		return nil
	}
	if ast.IsFunctionLike(declaration) && declaration.Body() != nil {
		return declaration
	}
	if declaration.Kind == ast.KindVariableDeclaration && proof.immutable(declaration) {
		if initializer := declaration.AsVariableDeclaration().Initializer; initializer != nil {
			return proof.functionValue(initializer, visited)
		}
	}
	return nil
}

// A parameter can be captured only when its entire source function never rebinds it.
// We deliberately include writes in nested closures and after the parallel call.
func (proof *parallelProof) immutable(declaration *ast.Node) bool {
	if declaration.Kind == ast.KindFunctionDeclaration {
		return true
	}
	if declaration.Kind == ast.KindVariableDeclaration || declaration.Kind == ast.KindBindingElement {
		for node := declaration.Parent; node != nil; node = node.Parent {
			if node.Kind == ast.KindVariableDeclarationList {
				return node.Flags&ast.NodeFlagsConstant != 0
			}
		}
		return false
	}
	return declaration.Kind == ast.KindParameter && !proof.reassigned(declaration)
}

func parallelWrite(node *ast.Node) *ast.Node {
	if node.Kind == ast.KindBinaryExpression && ast.IsAssignmentOperator(node.AsBinaryExpression().OperatorToken.Kind) {
		return node.AsBinaryExpression().Left
	}
	if node.Kind == ast.KindPrefixUnaryExpression {
		expression := node.AsPrefixUnaryExpression()
		if expression.Operator == ast.KindPlusPlusToken || expression.Operator == ast.KindMinusMinusToken {
			return expression.Operand
		}
	}
	if node.Kind == ast.KindPostfixUnaryExpression {
		return node.AsPostfixUnaryExpression().Operand
	}
	if node.Kind == ast.KindDeleteExpression {
		return node.AsDeleteExpression().Expression
	}
	return nil
}

func (proof *parallelProof) reassigned(declaration *ast.Node) bool {
	symbol := proof.lowering.symbol(declaration.Name())
	found := false
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if found || ast.IsPartOfTypeNode(node) {
			return false
		}
		if target := parallelWrite(node); target != nil {
			var names ast.Visitor
			names = func(name *ast.Node) bool {
				if ast.IsIdentifier(name) && proof.lowering.valueSymbol(name) == symbol {
					found = true
				}
				// A field/element write doesn't rebind its receiver.
				if name.Kind == ast.KindPropertyAccessExpression || name.Kind == ast.KindElementAccessExpression {
					return false
				}
				return name.ForEachChild(names)
			}
			names(ast.SkipParentheses(target))
		}
		return node.ForEachChild(visit)
	}
	ast.GetSourceFileOfNode(declaration).AsNode().ForEachChild(visit)
	return found
}

func (proof *parallelProof) capture(node, owner *ast.Node, chain []string) error {
	declaration := proof.declaration(node)
	if declaration != nil && parallelInside(declaration, owner) {
		return nil
	}
	if declaration == nil {
		return proof.effect(node, chain, "reads a binding whose declaration isn't known")
	}
	name := node.Text()
	proof.global(node)
	if !proof.immutable(declaration) {
		return &Refused{
			Where: proof.lowering.program.Where(node),
			What:  "task capture '" + name + "' is not shareable: " + name + " is not an immutable binding",
			Fix:   parallelMoveFix,
		}
	}
	if work := proof.functionValue(node, map[*ast.Symbol]bool{}); work != nil {
		return proof.function(work, chain)
	}
	if why := proof.lowering.shareableWith(
		proof.lowering.concrete(proof.lowering.checker.GetTypeOfSymbol(proof.symbol(node))),
		name,
		node,
		proof.shareableFunctions,
	); why != "" {
		return &Refused{
			Where: proof.lowering.program.Where(node),
			What:  "task capture '" + name + "' is not shareable: " + why,
			Fix:   parallelMoveFix,
		}
	}
	return nil
}

func (proof *parallelProof) function(node *ast.Node, chain []string) error {
	if proof.active[node] || proof.checked[node] {
		return nil
	}
	proof.active[node] = true
	defer delete(proof.active, node)
	name := "work"
	if node.Name() != nil {
		name = node.Name().Text()
	}
	reached := append(append([]string{}, chain...), name)
	if ast.HasSyntacticModifier(node, ast.ModifierFlagsAsync) {
		return &Refused{
			Where: proof.lowering.program.Where(node),
			What:  "async work in parallelMap is part 3 (#p286ycm)",
			Fix:   "use synchronous work until concurrency part 3",
		}
	}
	var found error
	var captures []*ast.Node
	var visit ast.Visitor
	visit = func(child *ast.Node) bool {
		if found != nil || ast.IsPartOfTypeNode(child) {
			return false
		}
		if child.Kind == ast.KindAwaitExpression {
			found = &Refused{
				Where: proof.lowering.program.Where(child),
				What:  "async work in parallelMap is part 3 (#p286ycm)",
				Fix:   "use synchronous work until concurrency part 3",
			}
			return false
		}
		if target := parallelWrite(child); target != nil {
			found = proof.write(target, node, reached)
			if found != nil {
				return false
			}
		}
		if child.Kind == ast.KindThisKeyword {
			found = proof.effect(child, reached, "reaches this, whose task ownership isn't proven")
			return false
		}
		if child.Kind == ast.KindCallExpression || child.Kind == ast.KindNewExpression {
			found = proof.call(child, node, reached)
			return false
		}
		if ast.IsFunctionLike(child) {
			found = proof.function(child, reached)
			return false
		}
		if parallelReference(child) {
			declaration := proof.declaration(child)
			if declaration == nil || !parallelInside(declaration, node) {
				captures = append(captures, child)
			}
		}
		return child.ForEachChild(visit)
	}
	// Parameter defaults run in the task too.
	for _, parameter := range node.Parameters() {
		if initializer := parameter.AsParameterDeclaration().Initializer; initializer != nil {
			visit(initializer)
		}
	}
	visit(node.Body())
	if found != nil {
		return found
	}
	for _, capture := range captures {
		if proof.lowering.checker.GetTypeAtLocation(capture).Flags()&checker.TypeFlagsUndefined != 0 &&
			capture.Text() == "undefined" {
			continue
		}
		if captureError := proof.capture(capture, node, reached); captureError != nil {
			return captureError
		}
	}
	proof.checked[node] = true
	return nil
}

// Only direct slots of a never-rebound local allocation qualify. Following a field
// of a fresh object could reach an item or capture stored there, so is conservative.
func (proof *parallelProof) fresh(node, owner *ast.Node) bool {
	bare := ast.SkipParentheses(node)
	if bare.Kind == ast.KindObjectLiteralExpression || bare.Kind == ast.KindArrayLiteralExpression {
		return true
	}
	if !ast.IsIdentifier(bare) {
		return false
	}
	declaration := proof.declaration(bare)
	if declaration == nil ||
		!parallelInside(declaration, owner) ||
		declaration.Kind != ast.KindVariableDeclaration ||
		proof.reassigned(declaration) {
		return false
	}
	initializer := declaration.AsVariableDeclaration().Initializer
	if initializer == nil {
		return false
	}
	initializer = ast.SkipParentheses(initializer)
	return initializer.Kind == ast.KindObjectLiteralExpression || initializer.Kind == ast.KindArrayLiteralExpression ||
		(initializer.Kind == ast.KindNewExpression && (proof.lowering.isLibraryGlobal(
			initializer.AsNewExpression().Expression,
			"Map",
		) || proof.lowering.isLibraryGlobal(initializer.AsNewExpression().Expression, "Set")))
}

func (proof *parallelProof) write(target, owner *ast.Node, chain []string) error {
	bare := ast.SkipParentheses(target)
	if _, environment := proof.lowering.nodeEnvironmentAccess(bare); environment {
		return proof.effect(bare, chain, "writes the process environment")
	}
	if ast.IsIdentifier(bare) {
		declaration := proof.declaration(bare)
		if declaration != nil && parallelInside(declaration, owner) {
			return nil
		}
		kind := "capture"
		if declaration != nil {
			kind = "global"
			for parent := declaration.Parent; parent != nil; parent = parent.Parent {
				if ast.IsFunctionLike(parent) {
					kind = "capture"
					break
				}
			}
		}
		return proof.effect(bare, chain, "writes the "+kind+" '"+bare.Text()+"'")
	}
	if bare.Kind == ast.KindPropertyAccessExpression &&
		proof.fresh(bare.AsPropertyAccessExpression().Expression, owner) {
		return nil
	}
	if bare.Kind == ast.KindElementAccessExpression &&
		proof.fresh(bare.AsElementAccessExpression().Expression, owner) {
		return nil
	}
	return proof.effect(bare, chain, "writes an item, capture, or object not proven allocated by the task")
}

func (proof *parallelProof) call(node, owner *ast.Node, chain []string) error {
	var callee *ast.Node
	var arguments []*ast.Node
	if node.Kind == ast.KindCallExpression {
		callee = ast.SkipParentheses(node.AsCallExpression().Expression)
		arguments = nodesOf(node.AsCallExpression().Arguments)
	} else {
		callee = ast.SkipParentheses(node.AsNewExpression().Expression)
		arguments = nodesOf(node.AsNewExpression().Arguments)
	}
	// Every argument's evaluation and every callback body must be proved too.
	for _, argument := range arguments {
		if len(
			proof.lowering.checker.GetSignaturesOfType(
				proof.lowering.checker.GetTypeAtLocation(argument),
				checker.SignatureKindCall,
			),
		) > 0 && proof.functionValue(argument, map[*ast.Symbol]bool{}) == nil {
			return proof.effect(node, chain, "calls a closure whose body isn't known")
		}
		if expressionError := proof.expression(argument, owner, chain); expressionError != nil {
			return expressionError
		}
	}
	if proof.lowering.isPreludeFunction(callee, "parallelMap") {
		return proof.lowering.checkParallelMap(node)
	}
	if file := proof.lowering.hostFileCall(callee); file != "" {
		return proof.effect(node, chain, "calls effectful File."+file)
	}
	for _, name := range []string{
		"readDirectory",
		"fileStatus",
		"programArguments",
	} {
		if proof.lowering.isPreludeFunction(callee, name) {
			return proof.effect(node, chain, "calls effectful "+name)
		}
	}
	for _, name := range []string{"panic", "utf8At", "utf8ByteLength"} {
		if proof.lowering.isPreludeFunction(callee, name) {
			return nil
		}
	}
	if proof.lowering.isLibraryGlobal(callee, "Date") {
		return proof.effect(node, chain, "calls effectful Date")
	}
	if callee.Kind == ast.KindPropertyAccessExpression {
		access := callee.AsPropertyAccessExpression()
		receiver, method := access.Expression, access.Name().Text()
		if proof.lowering.isLibraryGlobal(receiver, "console") || proof.lowering.isConsole(callee) {
			return proof.effect(node, chain, "calls effectful console."+method)
		}
		if proof.lowering.isLibraryGlobal(receiver, "Math") && method == "random" {
			return proof.effect(node, chain, "calls effectful Math.random")
		}
		if proof.lowering.isLibraryGlobal(receiver, "Date") {
			return proof.effect(node, chain, "calls effectful Date."+method)
		}
		if proof.lowering.isLibraryGlobal(receiver, "Math") ||
			proof.lowering.isLibraryGlobal(receiver, "Number") ||
			proof.lowering.isLibraryGlobal(receiver, "String") {
			if proof.lowering.libraryMember(callee) {
				return nil
			}
		}
		if expressionError := proof.expression(receiver, owner, chain); expressionError != nil {
			return expressionError
		}
		if symbol := proof.lowering.symbol(callee); symbol != nil &&
			len(symbol.Declarations()) > 0 &&
			load.IsLibrary(ast.GetSourceFileOfNode(symbol.Declarations()[0])) {
			subjectType := proof.lowering.checker.GetNonNullableType(proof.lowering.checker.GetTypeAtLocation(receiver))
			if subjectType.Flags()&(checker.TypeFlagsStringLike|checker.TypeFlagsNumberLike) != 0 {
				return nil
			}
			if proof.lowering.isArrayType(subjectType) ||
				proof.lowering.isLibraryType(subjectType, "Map", "ReadonlyMap", "Set", "ReadonlySet") {
				switch method {
				case "set", "add", "delete", "clear", "push", "pop", "shift", "unshift", "splice", "fill", "sort",
					"reverse", "copyWithin":
					if proof.fresh(receiver, owner) {
						return nil
					}
					return proof.effect(
						node,
						chain,
						"calls mutating "+method+" on an object not proven allocated by the task",
					)
				case "get", "has", "at", "join", "slice", "concat", "includes", "indexOf", "lastIndexOf", "map",
					"filter", "find", "findIndex", "every", "some", "forEach", "reduce", "keys", "values", "entries":
					// A callback argument must have a body we can inspect, not merely a Shareable type.
					for _, argument := range arguments {
						if len(proof.lowering.checker.GetSignaturesOfType(
							proof.lowering.checker.GetTypeAtLocation(argument),
							checker.SignatureKindCall,
						)) > 0 && proof.functionValue(argument, map[*ast.Symbol]bool{}) == nil {
							return proof.effect(node, chain, "calls a closure whose body isn't known")
						}
					}
					return nil
				}
			}
		}
		return proof.effect(node, chain, "calls a method whose complete dispatch hierarchy isn't proven")
	}
	for _, name := range []string{"String", "Number", "Boolean", "Error", "Map", "Set"} {
		if proof.lowering.isLibraryGlobal(callee, name) {
			return nil
		}
	}
	if work := proof.functionValue(callee, map[*ast.Symbol]bool{}); work != nil {
		proof.global(callee)
		if ast.IsIdentifier(callee) {
			declaration := proof.declaration(callee)
			if declaration != nil && declaration.Kind != ast.KindFunctionDeclaration && !proof.immutable(declaration) {
				return proof.capture(callee, owner, chain)
			}
		}
		return proof.function(work, chain)
	}
	return proof.effect(node, chain, "calls a closure whose body isn't known")
}

// Analyze an argument with the same rules as a body, retaining its lexical owner.
func (proof *parallelProof) expression(node, owner *ast.Node, chain []string) error {
	if ast.IsPartOfTypeNode(node) {
		return nil
	}
	if ast.IsFunctionLike(node) {
		return proof.function(node, chain)
	}
	if target := parallelWrite(node); target != nil {
		if writeError := proof.write(target, owner, chain); writeError != nil {
			return writeError
		}
	}
	if node.Kind == ast.KindCallExpression || node.Kind == ast.KindNewExpression {
		return proof.call(node, owner, chain)
	}
	if parallelReference(node) {
		if node.Text() == "undefined" &&
			proof.lowering.checker.GetTypeAtLocation(node).Flags()&checker.TypeFlagsUndefined != 0 {
			return nil
		}
		return proof.capture(node, owner, chain)
	}
	var found error
	node.ForEachChild(func(child *ast.Node) bool {
		if found == nil {
			found = proof.expression(child, owner, chain)
		}
		return found != nil
	})
	return found
}

// Property names are not bindings. Shorthand properties are reads of bindings,
// even though the syntax tree also classifies their names as declaration names.
func parallelReference(node *ast.Node) bool {
	if !ast.IsIdentifier(node) {
		return false
	}
	if parent := node.Parent; parent != nil {
		if parent.Kind == ast.KindPropertyAccessExpression && parent.Name() == node {
			return false
		}
		if parent.Kind == ast.KindShorthandPropertyAssignment {
			return true
		}
	}
	return !ast.IsDeclarationName(node) && ast.IsExpressionNode(node)
}

func (proof *parallelProof) symbol(node *ast.Node) *ast.Symbol {
	if parent := node.Parent; parent != nil && parent.Kind == ast.KindShorthandPropertyAssignment {
		return proof.lowering.checker.GetShorthandAssignmentValueSymbol(parent)
	}
	return proof.lowering.symbol(node)
}

// Reference-valued globals need runtime marking even though ordinary lowering
// does not put them in a closure's environment. Their bindings are proven const.
func (proof *parallelProof) global(node *ast.Node) {
	declaration := proof.declaration(node)
	if declaration == nil ||
		(declaration.Kind != ast.KindVariableDeclaration && declaration.Kind != ast.KindBindingElement) {
		return
	}
	for parent := declaration.Parent; parent != nil; parent = parent.Parent {
		if ast.IsFunctionLike(parent) {
			return
		}
	}
	proof.globals = append(proof.globals, node)
}
