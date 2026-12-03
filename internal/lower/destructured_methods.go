package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/internal/load"
)

// Unlike erasedMethodField's compatible-allocation scan, this proof starts at
// the pattern's source. An unrelated new C() can own the same method that an
// object literal only stores as c.method.bind(c).
type destructuredMethodProof struct {
	*lowering
	modules []*ast.SourceFile
	active  map[*ast.Node]bool
}

func (lowering *lowering) detachableDestructuredMethod(where *ast.Node, field string) bool {
	modules, moduleOrderError := lowering.moduleOrder(lowering.program.Files()[0])
	if moduleOrderError != nil || where.Parent == nil || where.Parent.Parent == nil {
		return false
	}
	proof := destructuredMethodProof{lowering, modules, make(map[*ast.Node]bool)}
	owner := where.Parent.Parent
	if proof.mayReplaceMember(field) && !proof.freshParameterSource(owner) {
		return false
	}
	switch owner.Kind {
	case ast.KindVariableDeclaration, ast.KindParameter:
		return proof.patternSource(owner, field)
	case ast.KindBinaryExpression:
		binary := owner.AsBinaryExpression()
		return binary.Left == where.Parent &&
			binary.OperatorToken.Kind == ast.KindEqualsToken &&
			proof.value(binary.Right, field)
	}
	return false
}

// A direct write through any view naming the field must be considered. An
// unbounded element write or a library bulk write keeps the original stop.
// We do not infer that an alias is unmodified from its declared type alone.
func (proof *destructuredMethodProof) mayReplaceMember(name string) bool {
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		write := ast.IsAssignmentTarget(node) || node.Parent != nil && node.Parent.Kind == ast.KindDeleteExpression
		switch node.Kind {
		case ast.KindPropertyAccessExpression:
			if write && node.Name().Text() == name {
				return true
			}
		case ast.KindElementAccessExpression:
			if write {
				key := node.AsElementAccessExpression().ArgumentExpression
				if key == nil || key.Kind != ast.KindStringLiteral || key.Text() == name {
					return true
				}
			}
		case ast.KindCallExpression:
			call := node.AsCallExpression()
			callee := ast.SkipParentheses(call.Expression)
			if callee.Kind == ast.KindPropertyAccessExpression && proof.libraryMember(callee) {
				object := callee.AsPropertyAccessExpression().Expression
				switch callee.Name().Text() {
				case "assign", "set", "defineProperty", "defineProperties", "setPrototypeOf":
					if proof.isLibraryGlobal(object, "Object") || proof.isLibraryGlobal(object, "Reflect") {
						return true
					}
				}
			}
		}
		return node.ForEachChild(visit)
	}
	for _, module := range proof.modules {
		if module.AsNode().ForEachChild(visit) {
			return true
		}
	}
	return false
}

// A nonempty field selects a member of the value. An empty field asks whether
// the value itself is detachable. Cycles and unrecognized value roads fail closed.
func (proof *destructuredMethodProof) value(node *ast.Node, field string) bool {
	if node == nil {
		return false
	}
	unwrapped := ast.SkipParentheses(node)
	if proof.active[unwrapped] {
		return false
	}
	proof.active[unwrapped] = true
	defer delete(proof.active, unwrapped)

	switch unwrapped.Kind {
	case ast.KindArrowFunction:
		return field == ""
	case ast.KindCallExpression:
		callee := ast.SkipParentheses(unwrapped.AsCallExpression().Expression)
		if field == "" &&
			callee.Kind == ast.KindPropertyAccessExpression &&
			callee.Name().Text() == "bind" &&
			proof.libraryMember(callee) {
			return true // Ordinary lowering still judges the bind and its arguments.
		}
		function := proof.directFunction(callee)
		return function != nil && proof.results(function.Body(), field)
	case ast.KindObjectLiteralExpression:
		return field != "" && proof.literalMember(unwrapped, field)
	case ast.KindNewExpression:
		return field != "" && proof.instanceMember(unwrapped, field)
	case ast.KindIdentifier:
		symbol := proof.valueSymbol(unwrapped)
		if symbol == nil || len(symbol.Declarations) != 1 || proof.assignedSymbol(symbol) {
			return false
		}
		declaration := symbol.Declarations[0]
		switch declaration.Kind {
		case ast.KindVariableDeclaration:
			return proof.value(declaration.Initializer(), field)
		case ast.KindParameter:
			return proof.patternSource(declaration, field)
		case ast.KindBindingElement:
			if field != "" || declaration.Initializer() != nil {
				return false
			}
			binding := declaration.AsBindingElement()
			if binding.DotDotDotToken != nil || declaration.Parent.Kind != ast.KindObjectBindingPattern {
				return false
			}
			name := binding.PropertyName
			if name == nil {
				name = declaration.Name()
			}
			if !ast.IsIdentifier(name) && name.Kind != ast.KindStringLiteral {
				return false
			}
			return proof.patternSource(declaration.Parent.Parent, name.Text())
		}
	case ast.KindConditionalExpression:
		choice := unwrapped.AsConditionalExpression()
		return proof.value(choice.WhenTrue, field) && proof.value(choice.WhenFalse, field)
	case ast.KindAsExpression:
		return proof.value(unwrapped.AsAsExpression().Expression, field)
	case ast.KindNonNullExpression:
		return proof.value(unwrapped.AsNonNullExpression().Expression, field)
	}
	return false
}

func (proof *destructuredMethodProof) literalMember(node *ast.Node, field string) bool {
	var provider *ast.Node
	for _, member := range node.AsObjectLiteralExpression().Properties.Nodes {
		name, named := memberKeyText(member)
		if !named {
			// A spread or a computed key can replace a preceding instance.
			return false
		}
		if name == field {
			if provider != nil {
				return false
			}
			provider = member
		}
	}
	return proof.member(provider)
}

func (proof *destructuredMethodProof) instanceMember(node *ast.Node, field string) bool {
	ctor := node.AsNewExpression().Expression
	if !ast.IsIdentifier(ctor) {
		return false
	}
	symbol := proof.symbol(ctor)
	if symbol == nil || len(symbol.Declarations) != 1 || proof.assignedSymbol(symbol) {
		return false
	}
	class := symbol.Declarations[0]
	if class.Kind != ast.KindClassDeclaration || ast.GetClassExtendsHeritageElement(class) != nil {
		return false
	}
	for _, member := range class.Members() {
		if member.Kind == ast.KindConstructor && hasConstructorReturn(member.Body()) {
			return false
		}
	}
	slots := proof.checker.GetPropertyOfType(proof.checker.GetTypeAtLocation(node), field)
	if slots == nil {
		return false
	}
	roots := proof.checker.GetRootSymbols(slots)
	return len(roots) == 1 && len(roots[0].Declarations) == 1 && proof.member(roots[0].Declarations[0])
}

func (proof *destructuredMethodProof) member(node *ast.Node) bool {
	if node == nil || load.IsLibrary(ast.GetSourceFileOfNode(node)) {
		return false
	}
	switch node.Kind {
	case ast.KindPropertyAssignment, ast.KindPropertyDeclaration:
		return proof.value(node.Initializer(), "")
	case ast.KindShorthandPropertyAssignment:
		return proof.value(node.Name(), "")
	case ast.KindGetAccessor:
		return proof.results(node.Body(), "")
	}
	return false
}

func (proof *destructuredMethodProof) directFunction(callee *ast.Node) *ast.Node {
	if !ast.IsIdentifier(callee) {
		return nil
	}
	symbol := proof.symbol(callee)
	if symbol == nil || len(symbol.Declarations) != 1 || proof.assignedSymbol(symbol) {
		return nil
	}
	declaration := symbol.Declarations[0]
	if declaration.Kind != ast.KindFunctionDeclaration || declaration.Body() == nil {
		return nil
	}
	if generatorDeclaration(declaration) || ast.HasSyntacticModifier(declaration, ast.ModifierFlagsAsync) {
		return nil
	}
	return declaration
}

func (proof *destructuredMethodProof) results(body *ast.Node, field string) bool {
	if body == nil {
		return false
	}
	if body.Kind != ast.KindBlock {
		return proof.value(body, field)
	}
	statements := body.AsBlock().Statements.Nodes
	if len(statements) == 0 || statements[len(statements)-1].Kind != ast.KindReturnStatement {
		return false
	}
	var invalid ast.Visitor
	invalid = func(node *ast.Node) bool {
		if ast.IsFunctionLike(node) {
			return false
		}
		if node.Kind == ast.KindReturnStatement {
			return !proof.value(node.AsReturnStatement().Expression, field)
		}
		return node.ForEachChild(invalid)
	}
	return !body.ForEachChild(invalid)
}

// An inline data literal given straight to an object parameter pattern has
// no alias before its reads. This is the only exemption from the global write
// check. Accessors and spreads could expose or replace the original slots.
func (proof *destructuredMethodProof) freshParameterSource(owner *ast.Node) bool {
	if owner.Kind != ast.KindParameter || owner.Name().Kind != ast.KindObjectBindingPattern {
		return false
	}
	return proof.parameterArguments(owner, func(argument *ast.Node) bool {
		unwrapped := ast.SkipParentheses(argument)
		if unwrapped.Kind != ast.KindObjectLiteralExpression {
			return false
		}
		for _, member := range unwrapped.AsObjectLiteralExpression().Properties.Nodes {
			switch member.Kind {
			case ast.KindPropertyAssignment, ast.KindShorthandPropertyAssignment, ast.KindMethodDeclaration:
			default:
				return false
			}
		}
		return true
	})
}

func (proof *destructuredMethodProof) patternSource(owner *ast.Node, field string) bool {
	if owner.Kind == ast.KindVariableDeclaration {
		return !proof.mayReplaceMember(field) && proof.value(owner.Initializer(), field)
	}
	if owner.Kind != ast.KindParameter {
		return false
	}
	// This also covers a field selected from a forwarded destructured binding.
	if proof.mayReplaceMember(field) && !proof.freshParameterSource(owner) {
		return false
	}
	return proof.parameterArguments(owner, func(argument *ast.Node) bool {
		return proof.value(argument, field)
	})
}

func (proof *destructuredMethodProof) parameterArguments(owner *ast.Node, prove func(*ast.Node) bool) bool {
	if owner.Initializer() != nil || owner.AsParameterDeclaration().DotDotDotToken != nil {
		return false
	}
	if name := owner.Name(); ast.IsIdentifier(name) && proof.assignedSymbol(proof.symbol(name)) {
		return false
	}
	function := owner.Parent
	if function.Kind != ast.KindFunctionDeclaration || function.Name() == nil {
		return false
	}
	symbol := proof.valueSymbol(function.Name())
	if symbol == nil || len(symbol.Declarations) != 1 || proof.assignedSymbol(symbol) {
		return false
	}
	entry := proof.program.Files()[0].AsNode().Symbol()
	if entry != nil {
		for _, exported := range proof.checker.GetExportsOfModule(entry) {
			if proof.resolvedExport(exported) == symbol {
				return false
			}
		}
	}
	parameters := function.Parameters()
	// An explicit this parameter is first and consumes no call argument.
	if len(parameters) > 0 && ast.IsIdentifier(parameters[0].Name()) && parameters[0].Name().Text() == "this" {
		return false
	}
	index := -1
	for parameterIndex, parameter := range parameters {
		if parameter == owner {
			index = parameterIndex
			break
		}
	}
	if index < 0 {
		return false
	}
	found := false
	var invalid ast.Visitor
	invalid = func(node *ast.Node) bool {
		if node.Kind == ast.KindCallExpression {
			call := node.AsCallExpression()
			callee := ast.SkipParentheses(call.Expression)
			if ast.IsIdentifier(callee) && proof.valueSymbol(callee) == symbol {
				found = true
				if len(call.Arguments.Nodes) <= index || hasSpread(node) || !prove(call.Arguments.Nodes[index]) {
					return true
				}
				for _, argument := range call.Arguments.Nodes {
					if invalid(argument) {
						return true
					}
				}
				return false
			}
		}
		if ast.IsIdentifier(node) &&
			node != function.Name() &&
			!ast.IsPartOfTypeNode(node) &&
			proof.valueSymbol(node) == symbol {
			return true // Aliasing or an opaque call can add another provider.
		}
		return node.ForEachChild(invalid)
	}
	for _, module := range proof.modules {
		if module.AsNode().ForEachChild(invalid) {
			return false
		}
	}
	return found
}
