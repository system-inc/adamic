package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

var objectMethodConvention = &ast.Node{}
var arrowMethodConvention = &ast.Node{}

// A class method is statically called; own literal methods and arrow fields are closures with
// different argument layouts. A structural view must not hide a different layout.
func memberConvention(member *ast.Symbol) *ast.Node {
	if member == nil || len(member.Declarations()) == 0 {
		return nil
	}
	declaration := member.Declarations()[0]
	if declaration.Kind == ast.KindMethodDeclaration {
		if declaration.Parent.Kind == ast.KindClassDeclaration {
			return declaration.Parent
		}
		return objectMethodConvention
	}
	return arrowMethodConvention
}

// Fresh literal assignability performs excess-property checking. Runtime values do not lose
// their extra fields when viewed structurally, so compare required members individually instead.
func (lowering *lowering) iterationShapeFits(shape, view *checker.Type) bool {
	for _, expected := range lowering.checker.GetPropertiesOfType(view) {
		actual := lowering.checker.GetPropertyOfType(shape, expected.Name())
		if actual == nil {
			if expected.Flags()&ast.SymbolFlagsOptional != 0 {
				continue
			}
			return false
		}
		if actual.Flags()&ast.SymbolFlagsOptional != 0 && expected.Flags()&ast.SymbolFlagsOptional == 0 {
			return false
		}
		if !lowering.checker.IsTypeAssignableTo(
			lowering.checker.GetTypeOfSymbol(actual),
			lowering.checker.GetTypeOfSymbol(expected),
		) {
			return false
		}
	}
	return true
}

// A property typed as an ordinary callback can hide a literal method. Its closure needs a
// receiver argument. Do not read it using the callback convention until that origin is retained.
func (lowering *lowering) erasedLiteralMethod(node *ast.Node) error {
	access := node.AsPropertyAccessExpression()
	of, known := lowering.representation(lowering.checker.GetTypeAtLocation(node))
	if !known || of != ir.Closure {
		return nil
	}
	member := lowering.checker.GetSymbolAtLocation(node)
	if member != nil && literalMethod(member) {
		return nil
	}
	if lowering.optionalMemberPresenceTest(node) {
		// A presence test reads the slot and never calls what it holds, so the scan's literal arm, a
		// calling convention, doesn't apply, and checkOptionalMemberPresence judges what the receiver
		// may hold in place of its class arm, by reach rather than by every fitting allocation. The
		// refusal pass recorded it already (methodValueStop), for every road that lowers it.
		return nil
	}
	return lowering.erasedMethodField(node, lowering.checker.GetTypeAtLocation(access.Expression), access.Name().Text())
}

func (lowering *lowering) erasedMethodField(where *ast.Node, view *checker.Type, name string) error {
	modules, moduleOrderError := lowering.moduleOrder(lowering.program.Files()[0])
	if moduleOrderError != nil {
		return moduleOrderError
	}
	var found error
	var visit ast.Visitor
	visit = func(candidate *ast.Node) bool {
		if found != nil {
			return true
		}
		if candidate.Kind == ast.KindObjectLiteralExpression || candidate.Kind == ast.KindNewExpression {
			shape := lowering.checker.GetTypeAtLocation(candidate)
			field := lowering.checker.GetPropertyOfType(shape, name)
			if field != nil && lowering.iterationShapeFits(shape, view) {
				if literalMethod(field) {
					if isCallee(where) { // Calls carry the runtime closure's receiver convention.
						return candidate.ForEachChild(visit)
					}
					found = lowering.notYet(where, "a literal method through a view that erases its receiver")
					return true
				}
				for _, root := range lowering.checker.GetRootSymbols(field) {
					for _, declaration := range root.Declarations() {
						if declaration.Kind == ast.KindMethodDeclaration &&
							declaration.Parent.Kind == ast.KindClassDeclaration {
							// Method calls preserve the existing class prototype dispatch. Arrow-field
							// views and destructuring still erase the represented method origin.
							member := lowering.checker.GetPropertyOfType(
								lowering.checker.GetNonNullableType(view),
								name,
							)
							if isCallee(where) && (isClassInstance(lowering.checker.GetNonNullableType(view)) ||
								(member != nil && member.Flags()&ast.SymbolFlagsMethod != 0)) {
								continue
							}
							found = lowering.notYet(
								where,
								"a class method through a view that erases its prototype origin",
							)
							return true
						}
					}
				}
			}
		}
		return candidate.ForEachChild(visit)
	}
	for _, module := range modules {
		module.AsNode().ForEachChild(visit)
	}
	return found
}

// Known factories pin the actual method origins. Comparing every structurally compatible shape
// would otherwise refuse ordinary Range/Iterator class pairs with overlapping public fields.
func (lowering *lowering) iterationOrigin(
	written *ast.Node,
	members []*ast.Symbol,
	closePresence *bool,
	depth int,
) bool {
	if written == nil || depth > 16 {
		return false
	}
	node := ast.SkipParentheses(written)
	switch node.Kind {
	case ast.KindObjectLiteralExpression, ast.KindNewExpression, ast.KindThisKeyword:
		if node.Kind == ast.KindObjectLiteralExpression {
			for _, property := range node.AsObjectLiteralExpression().Properties.Nodes {
				if property.Kind == ast.KindSpreadAssignment {
					return false
				}
			}
		}
		if node.Kind == ast.KindNewExpression {
			class := lowering.classes[lowering.symbol(node.AsNewExpression().Expression)]
			if class == nil {
				return false
			}
			for _, member := range class.Members() {
				if member.Kind == ast.KindConstructor && hasConstructorReturn(member.Body()) {
					return false
				}
			}
		}
		shape := lowering.checker.GetTypeAtLocation(node)
		for _, expected := range members {
			actual := lowering.checker.GetPropertyOfType(shape, expected.Name())
			if actual == nil || !lowering.sameMemberOrigin(actual, expected) {
				return false
			}
		}
		if closePresence != nil && (lowering.checker.GetPropertyOfType(shape, "return") != nil) != *closePresence {
			return false
		}
		return true
	case ast.KindIdentifier:
		symbol := lowering.symbol(node)
		if symbol == nil || len(symbol.Declarations()) != 1 {
			return false
		}
		declaration := symbol.Declarations()[0]
		if declaration.Kind != ast.KindVariableDeclaration ||
			declaration.Parent == nil ||
			declaration.Parent.Flags&ast.NodeFlagsConst == 0 {
			return false
		}
		return lowering.iterationOrigin(
			declaration.AsVariableDeclaration().Initializer,
			members,
			closePresence,
			depth+1,
		)
	case ast.KindCallExpression:
		callee := ast.SkipParentheses(node.AsCallExpression().Expression)
		if !ast.IsIdentifier(callee) {
			return false
		}
		symbol := lowering.symbol(callee)
		if symbol == nil || len(symbol.Declarations()) != 1 {
			return false
		}
		body := lowering.iterationCallableBody(symbol, depth+1)
		return lowering.iterationReturns(body, members, closePresence, depth+1)
	case ast.KindConditionalExpression:
		expression := node.AsConditionalExpression()
		return lowering.iterationOrigin(expression.WhenTrue, members, closePresence, depth+1) &&
			lowering.iterationOrigin(expression.WhenFalse, members, closePresence, depth+1)
	}
	return false
}

func (lowering *lowering) sameMemberOrigin(actual, expected *ast.Symbol) bool {
	wanted := map[*ast.Node]bool{}
	for _, root := range lowering.checker.GetRootSymbols(expected) {
		for _, declaration := range root.Declarations() {
			wanted[declaration] = true
		}
	}
	count := 0
	for _, root := range lowering.checker.GetRootSymbols(actual) {
		for _, declaration := range root.Declarations() {
			if !wanted[declaration] {
				return false
			}
			count++
		}
	}
	return count > 0
}

func (lowering *lowering) iterationReturns(body *ast.Node, members []*ast.Symbol, closePresence *bool, depth int) bool {
	if body == nil {
		return false
	}
	if body.Kind != ast.KindBlock {
		return lowering.iterationOrigin(body, members, closePresence, depth+1)
	}
	found, sound := false, true
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if ast.IsFunctionLike(node) {
			return false
		}
		if node.Kind == ast.KindReturnStatement {
			found = true
			sound = sound &&
				lowering.iterationOrigin(node.AsReturnStatement().Expression, members, closePresence, depth+1)
			return false
		}
		return node.ForEachChild(visit)
	}
	body.ForEachChild(visit)
	return found && sound
}

func (lowering *lowering) iterationFactoryKnown(member *ast.Symbol, next, close *ast.Symbol) bool {
	roots := lowering.checker.GetRootSymbols(member)
	if len(roots) != 1 || len(roots[0].Declarations()) != 1 {
		return false
	}
	declaration := roots[0].Declarations()[0]
	var body *ast.Node
	switch declaration.Kind {
	case ast.KindMethodDeclaration:
		body = declaration.Body()
	case ast.KindPropertyAssignment:
		initializer := ast.SkipParentheses(declaration.AsPropertyAssignment().Initializer)
		if initializer.Kind == ast.KindArrowFunction {
			body = initializer.Body()
		}
	}
	members := []*ast.Symbol{next}
	if close != nil {
		members = append(members, close)
	}
	presence := close != nil
	return lowering.iterationReturns(body, members, &presence, 0)
}

func hasConstructorReturn(body *ast.Node) bool {
	if body == nil {
		return false
	}
	found := false
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if ast.IsFunctionLike(node) {
			return false
		}
		if node.Kind == ast.KindReturnStatement {
			found = true
			return true
		}
		return node.ForEachChild(visit)
	}
	body.ForEachChild(visit)
	return found
}

func (lowering *lowering) iterationCallableBody(symbol *ast.Symbol, depth int) *ast.Node {
	if symbol == nil || len(symbol.Declarations()) != 1 || depth > 16 {
		return nil
	}
	declaration := symbol.Declarations()[0]
	if declaration.Kind == ast.KindFunctionDeclaration {
		return declaration.Body()
	}
	if declaration.Kind != ast.KindVariableDeclaration ||
		declaration.Parent == nil ||
		declaration.Parent.Flags&ast.NodeFlagsConst == 0 {
		return nil
	}
	initializer := declaration.AsVariableDeclaration().Initializer
	if initializer == nil {
		return nil
	}
	initializer = ast.SkipParentheses(initializer)
	if initializer.Kind == ast.KindArrowFunction {
		return initializer.Body()
	}
	if ast.IsIdentifier(initializer) {
		return lowering.iterationCallableBody(lowering.symbol(initializer), depth+1)
	}
	return nil
}

// Generic classes are monomorphized. A readonly structural view can change their arguments
// without changing method declarations, so declaration identity alone is not a sufficient proof.
func (lowering *lowering) sameIterationClass(actual, expected *checker.Type) bool {
	concreteActual, concreteExpected := lowering.concrete(actual), lowering.concrete(expected)
	if !isClassInstance(concreteActual) ||
		!isClassInstance(concreteExpected) ||
		concreteActual.Symbol() != concreteExpected.Symbol() {
		return false
	}
	left, right := lowering.checker.GetTypeArguments(
		concreteActual,
	), lowering.checker.GetTypeArguments(concreteExpected)
	if len(left) != len(right) {
		return false
	}
	for index, argument := range left {
		other := right[index]
		if !lowering.checker.IsTypeAssignableTo(argument, other) ||
			!lowering.checker.IsTypeAssignableTo(other, argument) {
			return false
		}
		if (isClassInstance(argument) || isClassInstance(other)) && argument.Symbol() != other.Symbol() {
			return false
		}
	}
	return true
}

func (lowering *lowering) knownIterationClass(written *ast.Node, expected *checker.Type, depth int) bool {
	if written == nil || depth > 16 {
		return false
	}
	node := ast.SkipParentheses(written)
	switch node.Kind {
	case ast.KindNewExpression:
		return lowering.sameIterationClass(lowering.checker.GetTypeAtLocation(node), expected)
	case ast.KindIdentifier:
		symbol := lowering.symbol(node)
		if symbol == nil || len(symbol.Declarations()) != 1 {
			return false
		}
		declaration := symbol.Declarations()[0]
		if declaration.Kind != ast.KindVariableDeclaration ||
			declaration.Parent == nil ||
			declaration.Parent.Flags&ast.NodeFlagsConst == 0 {
			return false
		}
		return lowering.knownIterationClass(declaration.AsVariableDeclaration().Initializer, expected, depth+1)
	case ast.KindCallExpression:
		callee := ast.SkipParentheses(node.AsCallExpression().Expression)
		if !ast.IsIdentifier(callee) {
			return false
		}
		return lowering.iterationReturnsClass(
			lowering.iterationCallableBody(lowering.symbol(callee), depth+1),
			expected,
			nil,
			depth+1,
		)
	case ast.KindConditionalExpression:
		expression := node.AsConditionalExpression()
		return lowering.knownIterationClass(expression.WhenTrue, expected, depth+1) &&
			lowering.knownIterationClass(expression.WhenFalse, expected, depth+1)
	}
	return false
}

func (lowering *lowering) iterationReturnsClass(body *ast.Node, expected, receiver *checker.Type, depth int) bool {
	if body == nil {
		return false
	}
	matches := func(node *ast.Node) bool {
		if node != nil && ast.SkipParentheses(node).Kind == ast.KindThisKeyword {
			return receiver != nil && lowering.sameIterationClass(receiver, expected)
		}
		return lowering.knownIterationClass(node, expected, depth+1)
	}
	if body.Kind != ast.KindBlock {
		return matches(body)
	}
	found, sound := false, true
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if ast.IsFunctionLike(node) {
			return false
		}
		if node.Kind == ast.KindReturnStatement {
			found = true
			sound = sound && matches(node.AsReturnStatement().Expression)
			return false
		}
		return node.ForEachChild(visit)
	}
	body.ForEachChild(visit)
	return found && sound
}

func (lowering *lowering) genericIteratorFactoryKnown(member *ast.Symbol, source, iterator *checker.Type) bool {
	roots := lowering.checker.GetRootSymbols(member)
	if len(roots) != 1 || len(roots[0].Declarations()) != 1 {
		return false
	}
	declaration := roots[0].Declarations()[0]
	var body *ast.Node
	if declaration.Kind == ast.KindMethodDeclaration {
		body = declaration.Body()
	}
	return lowering.iterationReturnsClass(body, iterator, source, 0)
}

// A returned receiver keeps its dynamic subclass, even when the result annotation names
// the base. Follow local aliases too; they do not make this an exact base instance.
func (lowering *lowering) iterationFactoryReturnsThis(member *ast.Symbol) bool {
	var receiver func(*ast.Node, int) bool
	receiver = func(written *ast.Node, depth int) bool {
		if written == nil || depth > 16 {
			return false
		}
		node := ast.SkipParentheses(written)
		if node.Kind == ast.KindThisKeyword {
			return true
		}
		if ast.IsIdentifier(node) {
			symbol := lowering.symbol(node)
			if symbol != nil &&
				len(symbol.Declarations()) == 1 &&
				symbol.Declarations()[0].Kind == ast.KindVariableDeclaration {
				return receiver(symbol.Declarations()[0].AsVariableDeclaration().Initializer, depth+1)
			}
		}
		return false
	}
	for _, root := range lowering.checker.GetRootSymbols(member) {
		for _, declaration := range root.Declarations() {
			if declaration.Kind != ast.KindMethodDeclaration || declaration.Body() == nil {
				continue
			}
			found := false
			var visit ast.Visitor
			visit = func(node *ast.Node) bool {
				if ast.IsFunctionLike(node) {
					return false
				}
				if node.Kind == ast.KindReturnStatement && receiver(node.AsReturnStatement().Expression, 0) {
					found = true
					return true
				}
				return node.ForEachChild(visit)
			}
			declaration.Body().ForEachChild(visit)
			if found {
				return true
			}
		}
	}
	return false
}

// Unknown receiver origins matter only when a declared descendant can change the
// protocol. A factory returning a base receiver remains sound in a closed class tree.
func (lowering *lowering) iteratorReceiverOverrides(
	modules []*ast.SourceFile,
	iterator *checker.Type,
	next, close *ast.Symbol,
) bool {
	class := lowering.classNodeFor(iterator)
	if class == nil {
		return false
	}
	changed := false
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindClassDeclaration && node.Name() != nil && node != class {
			shape := lowering.checker.GetTypeAtLocation(node.Name())
			if lowering.classView(shape, class) != nil {
				actualNext := lowering.checker.GetPropertyOfType(shape, "next")
				actualClose := lowering.checker.GetPropertyOfType(shape, "return")
				if actualNext == nil ||
					!lowering.sameMemberOrigin(actualNext, next) ||
					(actualClose != nil) != (close != nil) ||
					(close != nil && !lowering.sameMemberOrigin(actualClose, close)) {
					changed = true
					return true
				}
			}
		}
		return node.ForEachChild(visit)
	}
	for _, module := range modules {
		module.AsNode().ForEachChild(visit)
	}
	return changed
}
