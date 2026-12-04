package lower

import (
	"fmt"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

type predicateFlowProof struct {
	lowering   *lowering
	function   *ast.Node
	parameter  *ast.Node
	declared   *checker.Type
	admitted   *checker.Type
	target     *checker.Type
	assertion  bool
	trueTypes  []*checker.Type
	lastReturn *ast.Node
	// lyingTag is why check refused a comparison on a tag that can lie, for the refusal to name.
	lyingTag string
}

type predicateFlowPath struct {
	flow    *ast.FlowNode
	checked bool
}

func (proof *predicateFlowProof) refused(node *ast.Node, reason string) *Refused {
	return &Refused{
		Where: proof.lowering.program.Where(node),
		What:  "a type predicate whose return is not proven (" + reason + ")",
		Fix:   "inline the check where you use it, or return a discriminant comparison on the unmodified parameter (adamic/no-type-predicate)",
	}
}

func (proof *predicateFlowProof) proveBody(node *ast.Node) error {
	function := proof.function
	paths := []predicateFlowPath{{flow: &ast.FlowNode{Flags: ast.FlowFlagsStart}}}
	var remaining []predicateFlowPath
	var bodyError error
	if function.Body().Kind == ast.KindBlock {
		remaining, bodyError = proof.statement(function.Body(), paths)
	} else {
		bodyError = proof.returned(function.Body(), function.Body(), paths)
	}
	if bodyError != nil {
		return bodyError
	}
	for _, path := range remaining {
		if !proof.assertion {
			return proof.refused(function.Body(), "implicit return is not a proven boolean")
		}
		if normalReturnError := proof.normalReturn(function.Body(), path); normalReturnError != nil {
			return normalReturnError
		}
	}
	if !proof.assertion &&
		len(proof.trueTypes) > 0 &&
		!checker.CheckerIsTypeIdenticalTo(
			proof.lowering.checker,
			proof.lowering.checker.GetUnionType(proof.trueTypes),
			proof.target,
		) {
		return proof.refused(
			proof.lastReturn,
			"the body's true narrowing does not match "+proof.lowering.checker.TypeToString(proof.target),
		)
	}
	return nil
}

func (proof *predicateFlowProof) narrowed(path predicateFlowPath, initial *checker.Type) *checker.Type {
	if path.flow.Node != nil &&
		proof.lowering.isArrayPredicateCall(path.flow.Node) &&
		proof.reference(
			ast.SkipParentheses(ast.SkipParentheses(path.flow.Node).AsCallExpression().Arguments.Nodes[0]),
		) {
		return proof.lowering.arrayPredicateMembers(initial, path.flow.Flags&ast.FlowFlagsTrueCondition != 0)
	}
	initialType := initial
	if proof.admitted != nil && initial == proof.declared {
		initialType = proof.admitted
	}
	return proof.lowering.concrete(
		predicateFlowType(
			proof.lowering.checker,
			proof.parameter.Name(),
			proof.declared,
			initialType,
			proof.function,
			path.flow,
		),
	)
}

func predicateBranch(path predicateFlowPath, expression *ast.Node, truth bool) predicateFlowPath {
	flags := ast.FlowFlagsFalseCondition
	if truth {
		flags = ast.FlowFlagsTrueCondition
	}
	return predicateFlowPath{flow: &ast.FlowNode{Flags: flags, Node: expression, Antecedent: path.flow}, checked: true}
}

// Immutable scalar arguments carry their admitted value type into the body.
// An object view does not certify its current tag without an actual test.
func (proof *predicateFlowProof) admittedValueProof() bool {
	return proof.admitted != nil &&
		proof.target.Flags()&(checker.TypeFlagsNumberLike|checker.TypeFlagsStringLike|checker.TypeFlagsBooleanLike|
			checker.TypeFlagsUndefined) != 0
}

func (proof *predicateFlowProof) normalReturn(node *ast.Node, path predicateFlowPath) error {
	narrowed := proof.narrowed(path, proof.declared)
	if (!path.checked && !proof.admittedValueProof()) ||
		!checker.CheckerIsTypeIdenticalTo(proof.lowering.checker, narrowed, proof.target) ||
		proof.lowering.nominalMismatch(narrowed, proof.target, map[[2]*checker.Type]bool{}) != nil {
		return proof.refused(
			node,
			"normal return has not narrowed "+
				proof.parameter.Name().Text()+
				" to "+
				proof.lowering.checker.TypeToString(proof.target),
		)
	}
	return nil
}

func (proof *predicateFlowProof) returned(node, written *ast.Node, paths []predicateFlowPath) error {
	proof.lastReturn = node
	if proof.assertion {
		if written != nil {
			return proof.refused(node, "an assertion must return without a value")
		}
		for _, path := range paths {
			if normalReturnError := proof.normalReturn(node, path); normalReturnError != nil {
				return normalReturnError
			}
		}
		return nil
	}
	if written == nil {
		return proof.refused(node, "return has no boolean check")
	}
	expression := ast.SkipParentheses(written)
	literal := expression.Kind == ast.KindTrueKeyword || expression.Kind == ast.KindFalseKeyword
	if !literal && !proof.check(expression) {
		return proof.untrusted(node, "return expression is not a trusted check on "+proof.parameter.Name().Text())
	}
	for _, path := range paths {
		for _, truth := range []bool{true, false} {
			if literal && truth != (expression.Kind == ast.KindTrueKeyword) {
				continue
			}
			branch := path
			if !literal {
				branch = predicateBranch(path, expression, truth)
			}
			// For a false path, an argument initially in the claimed type must be
			// impossible, as for inferred predicates. That proves the caller's else
			// narrowing independently of the true-return comparison.
			if truth {
				narrowed := proof.narrowed(branch, proof.declared)
				if (!branch.checked && !proof.admittedValueProof()) ||
					!proof.lowering.checker.IsTypeAssignableTo(narrowed, proof.target) ||
					proof.lowering.nominalMismatch(narrowed, proof.target, map[[2]*checker.Type]bool{}) != nil {
					return proof.refused(node, "true return narrows to "+
						proof.lowering.checker.TypeToString(narrowed)+
						", not "+
						proof.lowering.checker.TypeToString(proof.target))
				}
				proof.trueTypes = append(proof.trueTypes, narrowed)
			} else if proof.narrowed(branch, proof.target).Flags()&checker.TypeFlagsNever == 0 {
				return proof.refused(
					node,
					"false return can still contain "+proof.lowering.checker.TypeToString(proof.target),
				)
			}
		}
	}
	return nil
}

func (proof *predicateFlowProof) statement(node *ast.Node, paths []predicateFlowPath) ([]predicateFlowPath, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	if len(paths) > 256 {
		return nil, proof.refused(node, "too many return paths to prove")
	}
	switch node.Kind {
	case ast.KindBlock:
		remaining := paths
		for _, statement := range node.AsBlock().Statements.Nodes {
			var statementError error
			remaining, statementError = proof.statement(statement, remaining)
			if statementError != nil {
				return nil, statementError
			}
		}
		return remaining, nil
	case ast.KindIfStatement:
		statement := node.AsIfStatement()
		if !proof.check(statement.Expression) {
			return nil, proof.untrusted(node, "branch is not a trusted parameter check")
		}
		var then []predicateFlowPath
		var otherwise []predicateFlowPath
		for _, path := range paths {
			then = append(then, predicateBranch(path, statement.Expression, true))
			otherwise = append(otherwise, predicateBranch(path, statement.Expression, false))
		}
		then, statementError := proof.statement(statement.ThenStatement, then)
		if statementError != nil {
			return nil, statementError
		}
		if statement.ElseStatement != nil {
			otherwise, statementError = proof.statement(statement.ElseStatement, otherwise)
			if statementError != nil {
				return nil, statementError
			}
		}
		return append(then, otherwise...), nil
	case ast.KindReturnStatement:
		return nil, proof.returned(node, node.AsReturnStatement().Expression, paths)
	case ast.KindThrowStatement:
		return nil, nil
	case ast.KindEmptyStatement:
		return paths, nil
	case ast.KindExpressionStatement, ast.KindVariableStatement:
		// A call that never returns ends the path as a throw does: the prelude's panic, or a function
		// whose one body is proven never to return and that can't be replaced (neverCall, #8n7eet3), as
		// debug.ts's assertIsDefined calls fail. Its arguments run first, but nothing after it does.
		if node.Kind == ast.KindExpressionStatement &&
			(&predicateVerifier{lowering: proof.lowering}).neverCall(node.Expression(), map[*ast.Node]bool{}) {
			return nil, nil
		}
		if predicateEffects(node) {
			// Unknown calls and all writes can invalidate discriminants through an alias. Starting
			// over also prevents the checker from retaining stale readonly-property facts.
			restarted := make([]predicateFlowPath, len(paths))
			for index := range restarted {
				restarted[index] = predicateFlowPath{flow: &ast.FlowNode{Flags: ast.FlowFlagsStart}}
			}
			return restarted, nil
		}
		return paths, nil
	default:
		return nil, proof.refused(node, fmt.Sprintf("return paths through %s are not verified", node.Kind))
	}
}

// check recognizes only independently trusted narrowing expressions, with no calls, aliases,
// casts or computed property accesses. The checker still decides what each branch proves.
// censusTrustedTest (census_overload_proof.go) walks the same tree for an overload's body proof over
// its own leaves.
func (proof *predicateFlowProof) check(written *ast.Node) bool {
	node := ast.SkipParentheses(written)
	if node.Kind == ast.KindPrefixUnaryExpression &&
		node.AsPrefixUnaryExpression().Operator == ast.KindExclamationToken {
		return proof.check(node.AsPrefixUnaryExpression().Operand)
	}
	if proof.assertion && proof.target == predicateTrueType(proof.lowering.checker) && proof.reference(node) {
		return true
	}
	if proof.lowering.isArrayPredicateCall(node) {
		return proof.reference(ast.SkipParentheses(node.AsCallExpression().Arguments.Nodes[0])) &&
			(proof.lowering.arrayPredicateDomain(proof.declared) ||
				proof.declared.Flags()&checker.TypeFlagsUnknown != 0)
	}
	if node.Kind != ast.KindBinaryExpression {
		return false
	}
	binary := node.AsBinaryExpression()
	switch binary.OperatorToken.Kind {
	case ast.KindAmpersandAmpersandToken, ast.KindBarBarToken:
		return proof.check(binary.Left) && proof.check(binary.Right)
	case ast.KindInstanceOfKeyword:
		if !proof.reference(ast.SkipParentheses(binary.Left)) || binary.Right.Kind != ast.KindIdentifier {
			return false
		}
		symbol := proof.lowering.checker.GetSymbolAtLocation(binary.Right)
		if symbol != nil && symbol.Flags()&ast.SymbolFlagsAlias != 0 {
			symbol = proof.lowering.checker.GetAliasedSymbol(symbol)
		}
		return symbol != nil && symbol.Flags()&ast.SymbolFlagsClass != 0
	case ast.KindEqualsEqualsEqualsToken, ast.KindExclamationEqualsEqualsToken:
		if proof.tagCanLie(binary.Left) || proof.tagCanLie(binary.Right) {
			return false
		}
		return proof.checkedValue(binary.Left) && proof.literal(binary.Right) ||
			proof.checkedValue(binary.Right) && proof.literal(binary.Left)
	}
	return false
}

// tagCanLie reports whether written, past parentheses, reads a field off the parameter whose tags can lie
// in the union that reaches the body: a comparison on it proves no layout, whatever it's compared with
// (#drwm5pj). The checker would still narrow by it, so it's refused before the checker is asked.
func (proof *predicateFlowProof) tagCanLie(written *ast.Node) bool {
	value := ast.SkipParentheses(written)
	if value.Kind != ast.KindPropertyAccessExpression || !proof.checkedValue(value) {
		return false
	}
	incoming := proof.declared
	if proof.admitted != nil {
		incoming = proof.admitted
	}
	field := value.AsPropertyAccessExpression().Name().Text()
	hazard := proof.lowering.enumTagHazardOf(incoming, field)
	if hazard == enumTagNoHazard {
		return false
	}
	proof.lyingTag = predicateTagHazardReason(field, hazard)
	return true
}

// untrusted refuses a check, naming the tag that can lie when that was why, and reason otherwise.
func (proof *predicateFlowProof) untrusted(node *ast.Node, reason string) error {
	if proof.lyingTag == "" {
		return proof.refused(node, reason)
	}
	refused := proof.refused(node, proof.lyingTag)
	refused.lyingTag = proof.lyingTag
	return refused
}

func (proof *predicateFlowProof) reference(node *ast.Node) bool {
	return node.Kind == ast.KindIdentifier &&
		proof.lowering.checker.GetSymbolAtLocation(node) ==
			proof.lowering.checker.GetSymbolAtLocation(proof.parameter.Name())
}

func (proof *predicateFlowProof) checkedValue(written *ast.Node) bool {
	node := ast.SkipParentheses(written)
	if proof.reference(node) {
		return true
	}
	if node.Kind == ast.KindTypeOfExpression {
		return proof.reference(ast.SkipParentheses(node.AsTypeOfExpression().Expression))
	}
	return node.Kind == ast.KindPropertyAccessExpression &&
		proof.reference(ast.SkipParentheses(node.AsPropertyAccessExpression().Expression)) &&
		node.Flags&ast.NodeFlagsOptionalChain == 0
}

func (proof *predicateFlowProof) literal(written *ast.Node) bool {
	node := ast.SkipParentheses(written)
	switch node.Kind {
	case ast.KindStringLiteral, ast.KindNumericLiteral, ast.KindNullKeyword, ast.KindTrueKeyword, ast.KindFalseKeyword:
		return true
	case ast.KindIdentifier:
		return node.Text() == "undefined" &&
			proof.lowering.checker.GetSymbolAtLocation(node) == proof.lowering.checker.GetUndefinedSymbol()
	}
	return false
}

func predicateEffects(node *ast.Node) bool {
	switch node.Kind {
	case ast.KindPropertyAccessExpression, ast.KindElementAccessExpression:
		// A property read may dispatch a getter through a structural view.
		return true
	case ast.KindCallExpression, ast.KindNewExpression, ast.KindBinaryExpression:
		if node.Kind != ast.KindBinaryExpression ||
			ast.IsAssignmentOperator(node.AsBinaryExpression().OperatorToken.Kind) {
			return true
		}
	case ast.KindPostfixUnaryExpression, ast.KindFunctionDeclaration, ast.KindFunctionExpression, ast.KindArrowFunction:
		return true
	case ast.KindPrefixUnaryExpression:
		operator := node.AsPrefixUnaryExpression().Operator
		if operator == ast.KindPlusPlusToken || operator == ast.KindMinusMinusToken {
			return true
		}
	}
	return node.ForEachChild(predicateEffects)
}

func predicateTrueType(typeChecker *checker.Checker) *checker.Type {
	for _, member := range typeChecker.GetBooleanType().Types() {
		if member.AsLiteralType().Value() == true {
			return member
		}
	}
	// Invariant: the checker builds boolean as the union of its true and false literals when it's made.
	panic("checker boolean type has no true member")
}
