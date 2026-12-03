package lower

import (
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// A binding freezes its origin only when no write in the closed program replaces it.
// Indexed shape mutations select record storage and invalidate this allocation proof.
// Follow imported symbols and annotated aliases, but do not infer origins for parameters or calls.
func (l *lowering) enumerationProven(node *ast.Node, element *checker.Type, depth int) bool {
	if node == nil || depth > 32 {
		return false
	}
	node = ast.SkipParentheses(node)
	if l.enumObject(node) != nil {
		return true
	}
	if node.Kind == ast.KindAsExpression && ast.IsConstTypeReference(node.AsAsExpression().Type) {
		return l.enumerationProven(node.AsAsExpression().Expression, element, depth+1)
	}
	if node.Kind == ast.KindObjectLiteralExpression {
		if l.entriesRecordLiteral(node) {
			return false
		}
		for _, property := range node.AsObjectLiteralExpression().Properties.Nodes {
			if property.Kind != ast.KindPropertyAssignment && property.Kind != ast.KindShorthandPropertyAssignment {
				return false
			}
			if property.Kind == ast.KindPropertyAssignment &&
				l.uninitializedInitializer(property.AsPropertyAssignment().Initializer) {
				return false
			}
			name, known := l.methodName(property)
			if !known || name == "__proto__" {
				return false
			}
		}
		for _, field := range l.checker.GetPropertiesOfType(l.checker.GetTypeAtLocation(node)) {
			if field.Flags&ast.SymbolFlagsOptional != 0 || (!l.enumAssignable(
				l.checker.GetTypeOfSymbol(field),
				element,
			) || !l.checker.IsTypeAssignableTo(l.checker.GetTypeOfSymbol(field), element)) {
				return false
			}
		}
		return true
	}
	if !ast.IsIdentifier(node) {
		return false
	}
	symbol := l.symbol(node)
	if symbol == nil || len(symbol.Declarations) != 1 {
		return false
	}
	declaration := symbol.Declarations[0]
	if declaration.Kind != ast.KindVariableDeclaration {
		return false
	}
	if l.enumerationBindingWritten(symbol) {
		return false
	}
	return l.enumerationProven(declaration.AsVariableDeclaration().Initializer, element, depth+1)
}

func (l *lowering) enumerationBindingWritten(symbol *ast.Symbol) bool {
	modules, moduleOrderError := l.moduleOrder(l.program.Files()[0])
	if moduleOrderError != nil {
		return true
	}
	written := false
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		var target *ast.Node
		if node.Kind == ast.KindBinaryExpression &&
			ast.IsAssignmentOperator(node.AsBinaryExpression().OperatorToken.Kind) {
			target = node.AsBinaryExpression().Left
		}
		if node.Kind == ast.KindPrefixUnaryExpression {
			target = node.AsPrefixUnaryExpression().Operand
		}
		if node.Kind == ast.KindPostfixUnaryExpression {
			target = node.AsPostfixUnaryExpression().Operand
		}
		if node.Kind == ast.KindForOfStatement {
			target = node.AsForInOrOfStatement().Initializer
		}
		if target != nil {
			var inspect ast.Visitor
			inspect = func(part *ast.Node) bool {
				if ast.IsIdentifier(part) && l.valueSymbol(part) == symbol {
					written = true
				}
				return part.ForEachChild(inspect)
			}
			inspect(target)
		}
		return node.ForEachChild(visit)
	}
	for _, module := range modules {
		module.AsNode().ForEachChild(visit)
	}
	return written
}

// Native reflection currently represents own data descriptors only. Do not let an
// erased accessor origin become a slot read; accessor and symbol layouts are refused.
// An accessor is refused only where its object can reach operand, the value enumerated,
// and deep says the enumeration reads under it too (enumeration_accessor_reach.go).
func (l *lowering) enumerationDescriptors(where, operand *ast.Node, deep, checked bool) error {
	modules, moduleOrderError := l.moduleOrder(l.program.Files()[0])
	if moduleOrderError != nil {
		return moduleOrderError
	}
	// Ruling 10 follows #1atvfp5 (1c68b3ebd5): keys, values and entries
	// read only own properties. Language's literal test excludes identifier,
	// string and shorthand __proto__ keys and checks spreads recursively.
	var keyLiterals map[*ast.Node]int
	if !deep {
		keyLiterals = l.enumerationLiteralKeys(operand, modules)
	}
	reach := enumerationAccessorReach{operand: operand, deep: deep, modules: modules}
	var failure error
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if (node.Kind == ast.KindGetAccessor || node.Kind == ast.KindSetAccessor) &&
			l.enumerationAccessorReaches(node, &reach) {
			failure = &Refused{
				Where: l.program.Where(where),
				What:  "Object enumeration with getter or accessor descriptors",
				Fix:   "use own data properties for this first reflection implementation",
			}
		}
		if node.Kind == ast.KindObjectLiteralExpression {
			for _, property := range node.AsObjectLiteralExpression().Properties.Nodes {
				if keyLiterals == nil || keyLiterals[node] != 0 {
					if property.Name() != nil &&
						property.Name().Kind == ast.KindComputedPropertyName &&
						l.checker.GetTypeAtLocation(
							property.Name().AsComputedPropertyName().Expression,
						).Flags()&checker.TypeFlagsESSymbolLike != 0 {
						failure = &Refused{
							Where: l.program.Where(where),
							What:  "Object enumeration with symbol keys",
							Fix:   "use string-keyed own data properties for this first reflection implementation",
						}
					}
					name, known := l.methodName(property)
					if keyLiterals != nil && property.Name() != nil {
						name, known = property.Name().Text(), true
					}
					if known &&
						(strings.ContainsRune(name, 0) || strings.HasPrefix(name, "#") || name == iteratorSlot) {
						failure = l.notYet(where, "Object enumeration of a literal with reserved or symbol key storage")
					}
				}
				if property.Kind == ast.KindSpreadAssignment &&
					l.includesUndefined(l.checker.GetTypeAtLocation(property.AsSpreadAssignment().Expression)) {
					failure = l.notYet(where, "Object enumeration of a nullable spread with synthetic absent slots")
				}
			}
		}
		return node.ForEachChild(visit)
	}
	for _, module := range modules {
		module.AsNode().ForEachChild(visit)
	}
	// A checked view made anywhere in the program can put a getter-bearing object at a type this read,
	// so an admission beside an accessor is asked again once every view is made
	// (checkEnumerationReachViews). A program with no accessor has none to ask.
	if failure == nil && reach.read {
		l.enumerationReachSites = append(
			l.enumerationReachSites,
			enumerationReachSite{where: where, reach: reach, checked: checked},
		)
	}
	return failure
}
