package lower

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/load"
)

// Rows 153 to 155, Nov 29 (#etgb12g): a checked inline arrow carries its inferred claim into a reviewed slot.
func (l *lowering) checkedInferredArrowSlot(arrow *ast.Node) *checker.TypePredicate {
	if arrow == nil || arrow.Kind != ast.KindArrowFunction || arrow.Type() != nil || !l.checkedAssertionSource(arrow) ||
		ast.HasSyntacticModifier(arrow, ast.ModifierFlagsAsync) || len(arrow.TypeParameters()) != 0 {
		return nil
	}
	parameters := arrow.Parameters()
	if len(parameters) == 0 || parameters[0].Name().Kind != ast.KindIdentifier ||
		parameters[0].Initializer() != nil || parameters[0].AsParameterDeclaration().DotDotDotToken != nil {
		return nil
	}
	value := arrow
	for value.Parent != nil && value.Parent.Kind == ast.KindParenthesizedExpression {
		value = value.Parent
	}
	if value.Parent == nil || value.Parent.Kind != ast.KindCallExpression {
		return nil
	}
	call := value.Parent
	// A slot a caller set (slotSet) isn't the callee's parameter, so the arrow isn't judged against it.
	if l.slotSet(value) {
		return nil
	}
	signature := l.checker.GetResolvedSignature(call)
	if signature == nil {
		return nil
	}
	slot := -1
	for index, argument := range call.Arguments() {
		if argument.Kind == ast.KindSpreadElement {
			return nil
		}
		if argument == value {
			slot = index
		}
	}
	if slot < 0 || slot >= len(signature.Parameters()) || predicateContract(signature.Parameters()[slot]) == nil {
		return nil
	}
	if !l.inferredArrowConsumer(call, signature, slot) || !l.inferredArrowFalseUnchanged(call, signature) {
		return nil
	}
	body := arrow.Body()
	if body == nil {
		return nil
	}
	if body.Kind == ast.KindBlock {
		statements := body.AsBlock().Statements.Nodes
		if len(statements) != 1 || statements[0].Kind != ast.KindReturnStatement {
			return nil
		}
		body = statements[0].Expression()
	}
	claim := predicateOfSignature(l.checker, l.checker.GetSignatureFromDeclaration(arrow))
	if body == nil || claim == nil || claim.Kind() != checker.TypePredicateKindIdentifier ||
		claim.ParameterIndex() != 0 || claim.Type() == nil {
		return nil
	}
	consumer := signature.Declaration()
	name := consumer.Name().Text()
	retainsArray := name == "every" || name == "filter" && consumer.Kind == ast.KindFunctionDeclaration
	reach := &codeReach{functions: map[*ast.Node]bool{}, rejects: func(node *ast.Node) bool {
		return l.inferredArrowTagEffect(node, retainsArray)
	}}
	if !l.inferredArrowOperands(body, l.symbol(parameters[0].Name()), reach) || reach.everything {
		return nil
	}
	return claim
}

// A symbol and its reviewed implementation identify the tsc slot; a basename or a similarly named
// function supplied by the program does not establish what it does with a rejected element.
var inferredArrowTscConsumers = map[string]struct{ file, digest string }{
	"every":        {"core.ts", "52d657ca6c777c8e00e82c372068bdafc55bf852f058b3786ded3c4be8f4607d"},
	"find":         {"core.ts", "e6a826e60db4360dde6751ce71057b4fdee866b93ba8a16437d6e0a87d3346c1"},
	"filter":       {"core.ts", "645445b71ca12edc604ca6404c6f06c04d6d6627166d320fd60256e4b12a2ce8"},
	"findAncestor": {"utilitiesPublic.ts", "9f3a8e438393167388ae60a91b8dfcae0d39ea15af0ddfe354952ba3f70c61e4"},
}

func (l *lowering) inferredArrowConsumer(call *ast.Node, signature *checker.Signature, slot int) bool {
	declaration := signature.Declaration()
	if declaration == nil || declaration.Name() == nil || call.Flags&ast.NodeFlagsOptionalChain != 0 {
		return false
	}
	name := declaration.Name().Text()
	callee := ast.SkipParentheses(call.Expression())
	if load.IsLibrary(ast.GetSourceFileOfNode(declaration)) {
		if slot != 0 || callee.Kind != ast.KindPropertyAccessExpression || declaration.Kind != ast.KindMethodSignature ||
			declaration.Parent.Kind != ast.KindInterfaceDeclaration {
			return false
		}
		owner := declaration.Parent.Name().Text()
		symbol := l.symbol(callee)
		return (owner == "Array" || owner == "ReadonlyArray") && symbol != nil &&
			(l.checker.GetMergedSymbol(l.checker.GetTargetSymbol(symbol)) == l.checker.GetSymbolOfDeclaration(declaration) ||
				slices.Contains(symbol.Declarations, declaration) && l.declaredByLibrary(symbol)) && (name == "filter" || name == "find" || name == "every")
	}
	consumer, known := inferredArrowTscConsumers[name]
	if !known || slot != 1 {
		return false
	}
	implementation := l.inferredArrowDirectBody(call, signature)
	return matchesTscImplementation(implementation, consumer.file, consumer.digest)
}

func matchesTscImplementation(node *ast.Node, file, digest string) bool {
	return node != nil &&
		strings.HasSuffix(ast.GetSourceFileOfNode(node).FileName().AsString(), "/src/compiler/"+file) &&
		fmt.Sprintf("%x", sha256.Sum256([]byte(strings.ReplaceAll(sourceExpression(node), "\r\n", "\n")))) == digest
}

func (l *lowering) inferredArrowFalseUnchanged(call *ast.Node, signature *checker.Signature) bool {
	claim := predicateOfSignature(l.checker, signature)
	if claim == nil {
		return true
	}
	var reference *ast.Node
	switch claim.Kind() {
	case checker.TypePredicateKindIdentifier:
		index := int(claim.ParameterIndex())
		if index < 0 || index >= len(call.Arguments()) {
			return false
		}
		reference = call.Arguments()[index]
	case checker.TypePredicateKindThis:
		if callee := ast.SkipParentheses(call.Expression()); callee.Kind == ast.KindPropertyAccessExpression {
			reference = callee.Expression()
		}
	}
	if reference == nil {
		return false
	}
	reference = ast.SkipParentheses(reference)
	initial := l.checker.GetTypeAtLocation(reference)
	declared := initial
	if reference.Kind == ast.KindIdentifier || reference.Kind == ast.KindPropertyAccessExpression {
		if symbol := l.symbol(reference); symbol != nil {
			declared = l.checker.GetTypeOfSymbol(symbol)
		}
	}
	flow := &ast.FlowNode{Flags: ast.FlowFlagsFalseCondition, Node: call, Antecedent: &ast.FlowNode{Flags: ast.FlowFlagsStart}}
	narrowed := predicateFlowType(l.checker, reference, declared, initial, nil, flow)
	return checker.Checker_isTypeIdenticalTo(l.checker, l.concrete(declared), l.concrete(narrowed))
}

func (l *lowering) inferredArrowOperands(node *ast.Node, parameter *ast.Symbol, reach *codeReach) bool {
	node = ast.SkipParentheses(node)
	if node.Kind == ast.KindBinaryExpression {
		binary := node.AsBinaryExpression()
		operator := binary.OperatorToken.Kind
		return (operator == ast.KindAmpersandAmpersandToken || operator == ast.KindBarBarToken) &&
			l.inferredArrowOperands(binary.Left, parameter, reach) && l.inferredArrowOperands(binary.Right, parameter, reach)
	}
	if node.Kind != ast.KindCallExpression || node.Flags&ast.NodeFlagsOptionalChain != 0 {
		return false
	}
	signature := l.checker.GetResolvedSignature(node)
	if signature == nil {
		return false
	}
	claim := predicateOfSignature(l.checker, signature)
	arguments := node.Arguments()
	if claim == nil || claim.Kind() != checker.TypePredicateKindIdentifier || claim.Type() == nil ||
		claim.ParameterIndex() != 0 || len(arguments) == 0 || arguments[0].Kind != ast.KindIdentifier ||
		parameter == nil || l.valueSymbol(arguments[0]) != parameter || !l.checkedPredicateDeclaration(signature.Declaration()) {
		return false
	}
	body := l.inferredArrowDirectBody(node, signature)
	if body == nil {
		return false
	}
	// No intervening code in operand arguments, including a suspension or anything that can run a getter.
	for _, argument := range arguments[1:] {
		if !l.primitiveTyped(argument) || predicateEffects(argument) || l.mayRunCode(argument) || inferredArrowBangOrSuspend(argument) {
			return false
		}
	}
	l.reachFunction(body, reach)
	return true
}

func (l *lowering) inferredArrowDirectBody(call *ast.Node, signature *checker.Signature) *ast.Node {
	declaration := signature.Declaration()
	if !l.directPredicateCallee(call.Expression(), declaration) || l.assignedSymbol(l.symbol(declaration.Name())) {
		return nil
	}
	if declaration.Body() != nil {
		return declaration
	}
	return l.censusImplementation(declaration)
}

func (l *lowering) inferredArrowTagEffect(node *ast.Node, retainsArray bool) bool {
	if node.Kind == ast.KindAwaitExpression || node.Kind == ast.KindYieldExpression {
		return true
	}
	if node.Kind == ast.KindDeleteExpression {
		node = ast.SkipParentheses(node.Expression())
	} else if !ast.IsAssignmentTarget(node) {
		return false
	}
	switch node.Kind {
	case ast.KindPropertyAccessExpression:
		return node.Name().Text() == "kind" || l.accessorName(node.Name().Text())
	case ast.KindElementAccessExpression:
		key := ast.SkipParentheses(node.AsElementAccessExpression().ArgumentExpression)
		return retainsArray || (key.Kind != ast.KindStringLiteral && key.Kind != ast.KindNumericLiteral) ||
			key.Text() == "kind" || !l.elementReadRunsNothing()
	}
	return false
}

func inferredArrowBangOrSuspend(node *ast.Node) bool {
	switch node.Kind {
	case ast.KindAwaitExpression, ast.KindYieldExpression, ast.KindNonNullExpression:
		return true
	case ast.KindPrefixUnaryExpression:
		if node.AsPrefixUnaryExpression().Operator == ast.KindExclamationToken {
			return true
		}
	}
	return node.ForEachChild(inferredArrowBangOrSuspend)
}
