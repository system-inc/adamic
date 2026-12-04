package lower

import (
	"fmt"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

type parallelMoveSite struct {
	node   *ast.Node
	mapper *typeMapper
}

// Preflight and callback validation may revisit a source call. Classify its
// items argument once per instantiation, and allocate only for parallelMap sites.
func (lowering *lowering) parallelMoves(node *ast.Node) bool {
	site := parallelMoveSite{node: node, mapper: lowering.typeMapper}
	if moved, known := lowering.parallelMoveDemand[site]; known {
		return moved
	}
	moved := lowering.classifyParallelMove(node)
	if lowering.parallelMoveDemand == nil {
		lowering.parallelMoveDemand = map[parallelMoveSite]bool{}
	}
	lowering.parallelMoveDemand[site] = moved
	return moved
}

// The prototype selects mutable arrays of records without recursively testing
// their callback types. The construction proof below judges the actual graph.
// The prototype proves exclusivity by construction. It does not mistake the
// cycle proof's confinement, or reuse's root count, for whole-graph ownership.
func (lowering *lowering) classifyParallelMove(node *ast.Node) bool {
	arguments := node.AsCallExpression().Arguments.Nodes
	if len(arguments) != 2 {
		return false
	}
	items := lowering.concrete(lowering.checker.GetTypeAtLocation(arguments[0]))
	if !lowering.isArrayType(items) || lowering.isLibraryType(items, "ReadonlyArray") {
		return false
	}
	for _, element := range lowering.checker.GetTypeArguments(items) {
		if element.Flags()&checker.TypeFlagsObject != 0 {
			return true
		}
	}
	return false
}

func (lowering *lowering) moveRefused(where *ast.Node, what string) error {
	fix := "return it through the results"
	if strings.HasPrefix(what, "use after move:") {
		fix = "don't use it after the parallelMap"
	}
	// The diagnostic names the failing proof path at the task boundary. There
	// are no ownership annotations or lifetime checks elsewhere in the language.
	message := what
	if strings.HasPrefix(what, "cannot move task result:") {
		path := "work.result"
		switch where.Kind {
		case ast.KindIdentifier, ast.KindPropertyAccessExpression, ast.KindElementAccessExpression:
			path = movePath(where)
		case ast.KindVariableDeclaration:
			path = movePath(where.Name())
		case ast.KindParameter:
			path = "work.parameters"
			for index, parameter := range where.Parent.Parameters() {
				if parameter == where {
					path += fmt.Sprintf("[%d]", index)
					break
				}
			}
			if ast.IsIdentifier(where.Name()) {
				path += "." + where.Name().Text()
			}
		case ast.KindCallExpression:
			callee := ast.SkipParentheses(where.AsCallExpression().Expression)
			path = "work.call"
			if ast.IsIdentifier(callee) || callee.Kind == ast.KindPropertyAccessExpression {
				path = movePath(callee)
			}
		case ast.KindArrowFunction:
			path = "work"
		}
		message = strings.Replace(what, "task result", path, 1)
	}
	return &Refused{Where: lowering.program.Where(where), What: message, Fix: fix}
}

func moveBlock(node *ast.Node) *ast.Node {
	for parent := node.Parent; parent != nil; parent = parent.Parent {
		if parent.Kind == ast.KindBlock || parent.Kind == ast.KindSourceFile {
			return parent
		}
	}
	return nil
}

func movePath(node *ast.Node) string {
	unwrapped := ast.SkipParentheses(node)
	if unwrapped.Kind == ast.KindPropertyAccessExpression {
		return movePath(unwrapped.AsPropertyAccessExpression().Expression) + "." + unwrapped.Name().Text()
	}
	if unwrapped.Kind == ast.KindElementAccessExpression {
		access := unwrapped.AsElementAccessExpression()
		index := ast.SkipParentheses(access.ArgumentExpression)
		if index.Kind == ast.KindNumericLiteral {
			return movePath(access.Expression) + "[" + index.Text() + "]"
		}
		return movePath(access.Expression) + "[]"
	}
	if ast.IsIdentifier(unwrapped) {
		return unwrapped.Text()
	}
	return "parallelMap.items"
}

// Source references are deliberately counted across the whole function and its
// closures, not just after the call. No earlier alias or repeated transfer can
// disappear because its binding looks dead at the source boundary.
func (lowering *lowering) checkMove(node *ast.Node) error {
	arguments := node.AsCallExpression().Arguments.Nodes
	items := ast.SkipParentheses(arguments[0])
	proof := &parallelProof{lowering: lowering}
	declaration := proof.declaration(items)
	if !ast.IsIdentifier(items) ||
		declaration == nil ||
		declaration.Kind != ast.KindVariableDeclaration ||
		!proof.immutable(declaration) {
		return lowering.moveRefused(items, "cannot move "+movePath(items)+": whole reachable ownership is not proven")
	}
	insideFunction := false
	for parent := declaration.Parent; parent != nil; parent = parent.Parent {
		if ast.IsFunctionLike(parent) {
			insideFunction = true
			break
		}
	}
	block := moveBlock(declaration)
	if !insideFunction ||
		block == nil ||
		block.Kind != ast.KindBlock ||
		moveBlock(node) != block ||
		declaration.Pos() >= node.Pos() {
		return lowering.moveRefused(
			items,
			"cannot move "+items.Text()+": the owner must be a local declared in the call's block",
		)
	}
	// A complete initializer has no evaluation after the transfer which might
	// throw or reach the source. Nested expression calls are outside this slice.
	if node.Parent.Kind != ast.KindVariableDeclaration || node.Parent.AsVariableDeclaration().Initializer != node {
		return lowering.moveRefused(
			node,
			"cannot move "+items.Text()+": parallelMap must be a complete variable initializer",
		)
	}
	initializer := declaration.AsVariableDeclaration().Initializer
	if initializer == nil || ast.SkipParentheses(initializer).Kind != ast.KindArrayLiteralExpression {
		return lowering.moveRefused(items, "cannot move "+items.Text()+": whole reachable ownership is not proven")
	}
	symbol := proof.symbol(items)
	var found error
	var visit ast.Visitor
	visit = func(child *ast.Node) bool {
		if found != nil || ast.IsPartOfTypeNode(child) {
			return false
		}
		if parallelReference(child) && proof.symbol(child) == symbol && child != items {
			path := child
			for path.Parent != nil && (path.Parent.Kind == ast.KindPropertyAccessExpression ||
				path.Parent.Kind == ast.KindElementAccessExpression) {
				path = path.Parent
			}
			if child.Pos() > node.End() {
				found = lowering.moveRefused(
					child,
					"use after move: "+movePath(path)+"; "+items.Text()+" was moved into parallelMap",
				)
			} else {
				found = lowering.moveRefused(
					child,
					"cannot move "+movePath(path)+": another variable, field or closure may reach the graph",
				)
			}
			return false
		}
		return child.ForEachChild(visit)
	}
	ast.GetSourceFileOfNode(node).AsNode().ForEachChild(visit)
	if found != nil {
		return found
	}
	elements := ast.SkipParentheses(initializer).AsArrayLiteralExpression().Elements.Nodes
	for index, element := range elements {
		path := fmt.Sprintf("%s[%d]", items.Text(), index)
		element = ast.SkipParentheses(element)
		if element.Kind != ast.KindObjectLiteralExpression {
			if element.Kind == ast.KindArrayLiteralExpression {
				return lowering.moveRefused(element, "cannot move "+path+"[]: nested array ownership is not proven")
			}
			if lowering.isLibraryType(lowering.concrete(lowering.checker.GetTypeAtLocation(element)), "Map") {
				return lowering.moveRefused(
					element,
					"cannot move "+path+".values[]: nested Map ownership is not proven",
				)
			}
			return lowering.moveRefused(
				element,
				"cannot move "+path+": element is not a fresh object literal with only scalar literal fields",
			)
		}
		for _, property := range element.AsObjectLiteralExpression().Properties.Nodes {
			if property.Kind != ast.KindPropertyAssignment || !ast.IsIdentifier(property.Name()) {
				return lowering.moveRefused(
					property,
					"cannot move "+path+": spread, shorthand and computed fields do not prove ownership",
				)
			}
			value := ast.SkipParentheses(property.AsPropertyAssignment().Initializer)
			if value.Kind != ast.KindNumericLiteral &&
				value.Kind != ast.KindTrueKeyword &&
				value.Kind != ast.KindFalseKeyword {
				fieldPath := path + "." + property.Name().Text()
				if lowering.checker.GetTypeAtLocation(value).Flags()&checker.TypeFlagsObject != 0 {
					return lowering.moveRefused(
						value,
						"cannot move "+fieldPath+": nested reachable ownership is not proven",
					)
				}
				return lowering.moveRefused(
					value,
					"cannot move "+fieldPath+": field is not a numeric or boolean literal",
				)
			}
		}
	}
	return lowering.checkMoveWork(arguments[1])
}

func (lowering *lowering) checkMoveWork(work *ast.Node) error {
	arrow := ast.SkipParentheses(work)
	if arrow.Kind != ast.KindArrowFunction ||
		ast.HasSyntacticModifier(arrow, ast.ModifierFlagsAsync) ||
		len(arrow.Parameters()) == 0 ||
		len(arrow.Parameters()) > 2 ||
		arrow.Body().Kind != ast.KindBlock {
		return lowering.moveRefused(
			arrow,
			"cannot move task result: work must be a synchronous inline arrow returning its owned item",
		)
	}
	for _, parameter := range arrow.Parameters() {
		if !ast.IsIdentifier(parameter.Name()) ||
			parameter.AsParameterDeclaration().Initializer != nil ||
			parameter.AsParameterDeclaration().DotDotDotToken != nil {
			return lowering.moveRefused(
				parameter,
				"cannot move task result: parameters must be plain bindings without defaults or rest",
			)
		}
	}
	parameter := arrow.Parameters()[0]
	proof := &parallelProof{lowering: lowering}
	item := lowering.symbol(parameter.Name())
	var found error
	returned := false
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if found != nil || ast.IsPartOfTypeNode(node) {
			return false
		}
		if ast.IsFunctionLike(node) ||
			node.Kind == ast.KindCallExpression ||
			node.Kind == ast.KindNewExpression ||
			node.Kind == ast.KindThisKeyword ||
			node.Kind == ast.KindThrowStatement {
			found = lowering.moveRefused(
				node,
				"cannot move task result: calls, closures, this and throws are outside the move prototype",
			)
			return false
		}
		if node.Kind == ast.KindReturnStatement {
			value := node.AsReturnStatement().Expression
			if value == nil ||
				!ast.IsIdentifier(ast.SkipParentheses(value)) ||
				proof.symbol(ast.SkipParentheses(value)) != item {
				found = lowering.moveRefused(node, "cannot move task result: return the owned item")
			} else {
				returned = true
			}
			return false
		}
		if target := parallelWrite(node); target != nil {
			target = ast.SkipParentheses(target)
			local := proof.declaration(target)
			allowed := ast.IsIdentifier(target) &&
				local != nil &&
				parallelInside(local, arrow) &&
				proof.symbol(target) != item
			if target.Kind == ast.KindPropertyAccessExpression {
				receiver := ast.SkipParentheses(target.AsPropertyAccessExpression().Expression)
				for receiver.Kind == ast.KindPropertyAccessExpression {
					receiver = ast.SkipParentheses(receiver.AsPropertyAccessExpression().Expression)
				}
				allowed = ast.IsIdentifier(receiver) && proof.symbol(receiver) == item
			}
			if !allowed {
				found = lowering.moveRefused(
					target,
					"cannot move task result: write only scalar item fields and task locals",
				)
				return false
			}
		}
		if parallelReference(node) {
			local := proof.declaration(node)
			if proof.symbol(node) == item {
				if node.Parent.Kind != ast.KindPropertyAccessExpression ||
					node.Parent.AsPropertyAccessExpression().Expression != node {
					found = lowering.moveRefused(
						node,
						"cannot move task result: the owned item may only be read through scalar fields or returned",
					)
					return false
				}
			} else if local == nil || !parallelInside(local, arrow) {
				found = lowering.moveRefused(node, "cannot move task result: captures are outside the move prototype")
				return false
			}
		}
		if node.Kind == ast.KindPropertyAccessExpression || node.Kind == ast.KindVariableDeclaration {
			scalar := lowering.checker.GetTypeAtLocation(node)
			if node.Kind == ast.KindVariableDeclaration {
				scalar = lowering.checker.GetTypeAtLocation(node.Name())
			}
			// A reference used only to traverse an owned path does not escape.
			// Input construction must prove the entire path before this can run.
			traversal := node.Kind == ast.KindPropertyAccessExpression &&
				node.Parent.Kind == ast.KindPropertyAccessExpression &&
				node.Parent.AsPropertyAccessExpression().Expression == node
			if !traversal && scalar.Flags()&(checker.TypeFlagsNumberLike|checker.TypeFlagsBooleanLike) == 0 {
				found = lowering.moveRefused(
					node,
					"cannot move task result: reference fields and locals are outside the move prototype",
				)
				return false
			}
		}
		return node.ForEachChild(visit)
	}
	visit(arrow.Body())
	if found != nil {
		return found
	}
	if !returned {
		return lowering.moveRefused(arrow, "cannot move task result: return the owned item")
	}
	return nil
}
