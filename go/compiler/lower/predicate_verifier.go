package lower

import (
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

type predicateVerifier struct {
	lowering   *lowering
	field      string
	truthiness bool
	cells      []string
	summaries  map[*ast.Node][]predicateTruth
	// target is the predicate verify is proving, and closedDomain whether its file is .a, where a tag test
	// proves the target's layout only over a parameter type closed by construction
	// (Adamic.md#classes.type-argument-binding as amended, #tvw1zkp; predicateTagDomainRefusal).
	target       *checker.Type
	closedDomain bool
}

func (verifier *predicateVerifier) kindTarget(subjectType *checker.Type) bool {
	if subjectType.Flags()&checker.TypeFlagsUnion != 0 {
		for _, memberType := range subjectType.Types() {
			if !verifier.kindTarget(memberType) {
				return false
			}
		}
		return true
	}
	return subjectType.Flags()&checker.TypeFlagsObject != 0 &&
		!isClassInstance(subjectType) &&
		verifier.lowering.fieldLiteral(subjectType, "kind") != nil
}

func (verifier *predicateVerifier) addKind(subjectType *checker.Type) {
	key, ok := predicateLiteral(subjectType)
	if !ok {
		return
	}
	for _, cell := range verifier.cells {
		if cell == key {
			return
		}
	}
	verifier.cells = append(verifier.cells, key)
}

func (verifier *predicateVerifier) collectKinds(declaration *ast.Node) {
	var addTarget func(*checker.Type)
	addTarget = func(subjectType *checker.Type) {
		if subjectType.Flags()&checker.TypeFlagsUnion != 0 {
			for _, memberType := range subjectType.Types() {
				addTarget(memberType)
			}
			return
		}
		if literal := verifier.lowering.fieldLiteral(subjectType, "kind"); literal != nil {
			verifier.addKind(literal)
		}
	}
	predicate := declaration.Type().AsTypePredicateNode()
	if predicate.Type != nil {
		addTarget(verifier.lowering.checker.GetTypeAtLocation(predicate.Type))
	}
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindBinaryExpression {
			expression := node.AsBinaryExpression()
			if expression.OperatorToken.Kind == ast.KindEqualsEqualsEqualsToken ||
				expression.OperatorToken.Kind == ast.KindExclamationEqualsEqualsToken {
				verifier.addKind(verifier.lowering.checker.GetTypeAtLocation(expression.Left))
				verifier.addKind(verifier.lowering.checker.GetTypeAtLocation(expression.Right))
			}
		}
		node.ForEachChild(visit)
		return false
	}
	declaration.Body().ForEachChild(visit)
}

func (verifier *predicateVerifier) wanted(subjectType *checker.Type, cell string) (bool, bool) {
	if subjectType.Flags()&checker.TypeFlagsUnion != 0 {
		answer := false
		for _, memberType := range subjectType.Types() {
			yes, ok := verifier.wanted(memberType, cell)
			if !ok {
				return false, false
			}
			answer = answer || yes
		}
		return answer, true
	}
	if verifier.field != "" {
		if !verifier.kindTarget(subjectType) {
			return false, false
		}
		key, ok := predicateLiteral(verifier.lowering.fieldLiteral(subjectType, verifier.field))
		return key == cell, ok
	}
	if !predicatePrimitiveTarget(subjectType) {
		return false, false
	}
	kinds := map[string]checker.TypeFlags{
		"string":    checker.TypeFlagsString,
		"number":    checker.TypeFlagsNumber,
		"boolean":   checker.TypeFlagsBoolean,
		"undefined": checker.TypeFlagsUndefined,
	}
	return subjectType.Flags()&kinds[cell] != 0, true
}

func (verifier *predicateVerifier) parameter(declaration *ast.Node) *ast.Symbol {
	predicate := declaration.Type().AsTypePredicateNode()
	for _, parameter := range declaration.Parameters() {
		if ast.IsIdentifier(parameter.Name()) && parameter.Name().Text() == predicate.ParameterName.Text() {
			return verifier.lowering.checker.GetSymbolAtLocation(parameter.Name())
		}
	}
	return nil
}

func (verifier *predicateVerifier) verify(declaration *ast.Node) ([]predicateTruth, error) {
	parameter := verifier.parameter(declaration)
	if parameter == nil || len(declaration.TypeParameters()) != 0 {
		return nil, predicateFailure(
			verifier.lowering,
			declaration,
			"a generic or non-parameter target has no body proof",
		)
	}
	for _, parameter := range declaration.Parameters() {
		declared := parameter.AsParameterDeclaration()
		if declared.Initializer != nil || declared.DotDotDotToken != nil || !ast.IsIdentifier(parameter.Name()) {
			return nil, predicateFailure(
				verifier.lowering,
				parameter,
				"parameter initialization may mutate the tested input before this return path",
			)
		}
	}
	predicate := declaration.Type().AsTypePredicateNode()
	if predicate.Type == nil {
		return nil, predicateFailure(verifier.lowering, declaration, "an assertion without a target type is not proved")
	}
	target := verifier.lowering.checker.GetTypeAtLocation(predicate.Type)
	verifier.target, verifier.closedDomain = target, strings.HasSuffix(
		verifier.lowering.program.FileName(ast.GetSourceFileOfNode(declaration)),
		".a",
	)
	summary := make([]predicateTruth, len(verifier.cells))
	for index, cell := range verifier.cells {
		wanted, ok := verifier.wanted(target, cell)
		if !ok {
			return nil, predicateFailure(
				verifier.lowering,
				declaration,
				"the target has an unsupported runtime contract",
			)
		}
		path := predicatePath{cell: index, locals: map[*ast.Symbol]predicateTruth{}}
		check := func(node *ast.Node, result predicateTruth) error {
			if predicate.AssertsModifier != nil {
				if !wanted {
					return predicateFailure(
						verifier.lowering,
						node,
						"normal return does not establish the asserted target",
					)
				}
			} else {
				if result&predicateTrue != 0 && !wanted {
					return predicateFailure(verifier.lowering, node, "true return does not establish the target")
				}
				if result&predicateFalse != 0 && wanted {
					return predicateFailure(verifier.lowering, node, "false return does not exclude the target")
				}
			}
			summary[index] |= result
			return nil
		}
		body := declaration.Body()
		if body.Kind != ast.KindBlock {
			result, expressionError := verifier.expression(body, parameter, path)
			if expressionError != nil {
				return nil, expressionError
			}
			if checkError := check(body, result); checkError != nil {
				return nil, checkError
			}
			continue
		}
		paths, statementsError := verifier.statements(
			body.AsBlock().Statements.Nodes,
			parameter,
			[]predicatePath{path},
			check,
		)
		if statementsError != nil {
			return nil, statementsError
		}
		if len(paths) > 0 {
			if predicate.AssertsModifier == nil {
				return nil, predicateFailure(verifier.lowering, body, "normal return has no boolean result")
			}
			if checkError := check(body, predicateTrue); checkError != nil {
				return nil, checkError
			}
		}
	}
	return summary, nil
}

func (verifier *predicateVerifier) expression(
	node *ast.Node,
	parameter *ast.Symbol,
	path predicatePath,
) (predicateTruth, error) {
	bare := ast.SkipParentheses(node)
	switch bare.Kind {
	case ast.KindTrueKeyword:
		return predicateTrue, nil
	case ast.KindFalseKeyword:
		return predicateFalse, nil
	case ast.KindIdentifier:
		if verifier.truthiness && verifier.sameParameter(bare, parameter) {
			if verifier.cells[path.cell] == "truthy" {
				return predicateTrue, nil
			}
			return predicateFalse, nil
		}
		if value, ok := path.locals[verifier.lowering.checker.GetSymbolAtLocation(bare)]; ok {
			return value, nil
		}
		return predicateEither, nil
	case ast.KindPrefixUnaryExpression:
		expression := bare.AsPrefixUnaryExpression()
		if expression.Operator == ast.KindExclamationToken {
			truth, expressionError := verifier.expression(expression.Operand, parameter, path)
			return predicateNot(truth), expressionError
		}
	case ast.KindBinaryExpression:
		expression := bare.AsBinaryExpression()
		if ast.IsAssignmentOperator(expression.OperatorToken.Kind) {
			return 0, predicateFailure(
				verifier.lowering,
				bare,
				"mutation invalidates the facts before this return path",
			)
		}
		if expression.OperatorToken.Kind == ast.KindAmpersandAmpersandToken ||
			expression.OperatorToken.Kind == ast.KindBarBarToken {
			truth, expressionError := verifier.expression(expression.Left, parameter, path)
			if expressionError != nil {
				return 0, expressionError
			}
			z, expressionError := verifier.expression(expression.Right, parameter, path)
			if expressionError != nil {
				return 0, expressionError
			}
			return predicateCombine(truth, z, expression.OperatorToken.Kind == ast.KindAmpersandAmpersandToken), nil
		}
		if expression.OperatorToken.Kind == ast.KindEqualsEqualsEqualsToken ||
			expression.OperatorToken.Kind == ast.KindExclamationEqualsEqualsToken {
			for _, pair := range [][2]*ast.Node{
				{expression.Left, expression.Right},
				{expression.Right, expression.Left},
			} {
				test := ast.SkipParentheses(pair[0])
				constant := pair[1]
				matched := false
				yes := false
				if verifier.field == "" &&
					test.Kind == ast.KindTypeOfExpression &&
					verifier.sameParameter(test.AsTypeOfExpression().Expression, parameter) &&
					constant.Kind == ast.KindStringLiteral {
					matched = true
					yes = verifier.cells[path.cell] == constant.Text()
				}
				if verifier.field != "" &&
					test.Kind == ast.KindPropertyAccessExpression &&
					test.Name().Text() == verifier.field &&
					verifier.sameParameter(test.AsPropertyAccessExpression().Expression, parameter) {
					// A cell holds every member with that tag value, so a tag that can lie in the
					// parameter's union doesn't partition it by member.
					// In .a a member closed by construction carries only its kind domain K(S), so it's no open
					// hazard there, and predicateTagDomainRefusal asks the closed question of every member whose
					// tag is the open enum (Adamic.md#narrowing.proven-predicates as amended, #tvw1zkp). .ts keeps the
					// hazard as it was.
					declared := verifier.lowering.checker.GetTypeOfSymbol(parameter)
					hazard := verifier.lowering.enumTagHazardOf(declared, verifier.field)
					if verifier.closedDomain {
						hazard = verifier.lowering.enumTagWalkHazardOf(declared, verifier.field)
					}
					if hazard != enumTagNoHazard {
						reason := predicateTagHazardReason(verifier.field, hazard)
						refused := predicateFailure(verifier.lowering, bare, reason)
						refused.lyingTag = reason
						return 0, refused
					}
					if verifier.closedDomain {
						if refused := verifier.lowering.predicateTagDomainRefusal(
							bare,
							declared,
							verifier.target,
							verifier.field,
						); refused != nil {
							return 0, refused
						}
					}
					key, ok := predicateLiteral(verifier.lowering.checker.GetTypeAtLocation(constant))
					if ok && verifier.constant(constant) {
						matched = true
						yes = verifier.cells[path.cell] == key
					}
				}
				if matched {
					if expression.OperatorToken.Kind == ast.KindExclamationEqualsEqualsToken {
						yes = !yes
					}
					if yes {
						return predicateTrue, nil
					}
					return predicateFalse, nil
				}
			}
		}
		// Pure comparisons outside the known partition provide no narrowing fact.
		if expression.OperatorToken.Kind == ast.KindGreaterThanToken ||
			expression.OperatorToken.Kind == ast.KindLessThanToken {
			if verifier.pure(expression.Left) && verifier.pure(expression.Right) {
				return predicateEither, nil
			}
		}
	case ast.KindCallExpression:
		call := bare.AsCallExpression()
		if len(call.Arguments.Nodes) != 1 ||
			!verifier.sameParameter(call.Arguments.Nodes[0], parameter) ||
			!ast.IsIdentifier(call.Expression) {
			break
		}
		symbol := verifier.lowering.symbol(call.Expression)
		if symbol != nil {
			for _, declaration := range symbol.Declarations() {
				if values, ok := verifier.summaries[declaration]; ok {
					// This summary partitions the helper's predicate parameter,
					// not an arbitrary argument with the same caller symbol.
					claim := predicateOfSignature(
						verifier.lowering.checker,
						verifier.lowering.checker.GetSignatureFromDeclaration(declaration),
					)
					if claim == nil || claim.ParameterIndex() != 0 {
						return 0, predicateFailure(
							verifier.lowering,
							bare,
							"helper argument 0 does not occupy its predicate parameter; pass the tested value at the helper's predicate parameter index",
						)
					}
					return values[path.cell], nil
				}
			}
		}
		return 0, predicateFailure(verifier.lowering, bare, "unconverged or opaque helper on this return path")
	}
	return 0, predicateFailure(verifier.lowering, bare, "opaque test or possible mutation on this return path")
}

func (verifier *predicateVerifier) sameParameter(node *ast.Node, parameter *ast.Symbol) bool {
	bare := ast.SkipParentheses(node)
	return ast.IsIdentifier(bare) && verifier.lowering.checker.GetSymbolAtLocation(bare) == parameter
}

func (verifier *predicateVerifier) constant(node *ast.Node) bool {
	bare := ast.SkipParentheses(node)
	switch bare.Kind {
	case ast.KindStringLiteral, ast.KindNumericLiteral, ast.KindTrueKeyword, ast.KindFalseKeyword:
		return true
	case ast.KindPropertyAccessExpression:
		symbol := verifier.lowering.checker.GetSymbolAtLocation(bare)
		return symbol != nil &&
			(symbol.Flags()&ast.SymbolFlagsEnumMember != 0 || verifier.lowering.checker.IsReadonlySymbol(symbol))
	}
	return false
}

func (verifier *predicateVerifier) pure(node *ast.Node) bool {
	bare := ast.SkipParentheses(node)
	return bare.Kind == ast.KindIdentifier || bare.Kind == ast.KindNumericLiteral || bare.Kind == ast.KindStringLiteral
}

func (verifier *predicateVerifier) statements(
	nodes []*ast.Node,
	parameter *ast.Symbol,
	paths []predicatePath,
	check func(*ast.Node, predicateTruth) error,
) ([]predicatePath, error) {
	reached := paths
	for _, statement := range nodes {
		var next []predicatePath
		for _, path := range reached {
			switch statement.Kind {
			case ast.KindBlock:
				result, statementsError := verifier.statements(
					statement.AsBlock().Statements.Nodes,
					parameter,
					[]predicatePath{path},
					check,
				)
				if statementsError != nil {
					return nil, statementsError
				}
				next = append(next, result...)
			case ast.KindReturnStatement:
				result := predicateTrue
				if expression := statement.AsReturnStatement().Expression; expression != nil {
					value, expressionError := verifier.expression(expression, parameter, path)
					if expressionError != nil {
						return nil, expressionError
					}
					result = value
				}
				if checkError := check(statement, result); checkError != nil {
					return nil, checkError
				}
			case ast.KindIfStatement:
				branch := statement.AsIfStatement()
				condition, expressionError := verifier.expression(branch.Expression, parameter, path)
				if expressionError != nil {
					return nil, expressionError
				}
				for _, side := range []struct {
					truth predicateTruth
					body  *ast.Node
				}{{predicateTrue, branch.ThenStatement}, {predicateFalse, branch.ElseStatement}} {
					if condition&side.truth == 0 {
						continue
					}
					branchPath := copyPredicatePath(path)
					if side.body != nil && verifier.neverStatement(side.body, map[*ast.Node]bool{}) {
						continue
					}
					if side.body == nil {
						next = append(next, branchPath)
						continue
					}
					result, statementsError := verifier.statements(
						[]*ast.Node{side.body},
						parameter,
						[]predicatePath{branchPath},
						check,
					)
					if statementsError != nil {
						return nil, statementsError
					}
					next = append(next, result...)
				}
			case ast.KindVariableStatement:
				for _, declaration := range statement.AsVariableStatement().
					DeclarationList.AsVariableDeclarationList().Declarations.Nodes {
					variable := declaration.AsVariableDeclaration()
					if !ast.IsIdentifier(declaration.Name()) || variable.Initializer == nil {
						return nil, predicateFailure(
							verifier.lowering,
							statement,
							"an unproven alias on this return path",
						)
					}
					value, expressionError := verifier.expression(variable.Initializer, parameter, path)
					if expressionError != nil {
						return nil, expressionError
					}
					path.locals[verifier.lowering.checker.GetSymbolAtLocation(declaration.Name())] = value
				}
				next = append(next, path)
			case ast.KindExpressionStatement:
				expression := statement.AsExpressionStatement().Expression
				if verifier.neverCall(expression, map[*ast.Node]bool{}) {
					continue
				}
				if verifier.lowering.isPanicCall(expression) {
					call := expression.AsCallExpression()
					for _, argument := range call.Arguments.Nodes {
						if !verifier.pure(argument) {
							return nil, predicateFailure(
								verifier.lowering,
								argument,
								"opaque panic argument may mutate this path",
							)
						}
					}
					continue
				}
				if verifier.truthiness && expression.Kind == ast.KindCallExpression {
					return nil, predicateFailure(
						verifier.lowering,
						statement,
						"a failure helper can return normally on this normal return path",
					)
				}
				_, expressionError := verifier.expression(expression, parameter, path)
				if expressionError != nil {
					return nil, expressionError
				}
				next = append(next, path)
			default:
				return nil, predicateFailure(
					verifier.lowering,
					statement,
					"unsupported control flow or mutation on this return path",
				)
			}
		}
		reached = next
	}
	return reached, nil
}

// A never annotation alone is not evidence, and neither is a body the call might not run. A call ends a
// path only when its callee can't be replaced and its one body never returns (#8n7eet3): the callee
// names, bare or through a namespace or module, a symbol whose one declaration is a function declaration
// with a body. A method, an object-literal member, a class member, a function value or a parameter can
// each be replaced through an alias, so the body read isn't the one that runs, and an overload set has
// no one body. Recursive or bodyless failure helpers have no termination summary.
// Mutates: visiting holds the declarations on the walk's path, each marked going in and deleted coming out, so the
// caller's set comes back as it went in.
func (verifier *predicateVerifier) neverCall(node *ast.Node, visiting map[*ast.Node]bool) bool {
	bare := ast.SkipParentheses(node)
	if bare.Kind != ast.KindCallExpression {
		return false
	}
	if verifier.lowering.isPanicCall(bare) {
		return true
	}
	callee := ast.SkipParentheses(bare.AsCallExpression().Expression)
	if !ast.IsIdentifier(callee) && callee.Kind != ast.KindPropertyAccessExpression {
		return false
	}
	symbol := verifier.lowering.symbol(callee)
	if symbol == nil || len(symbol.Declarations()) != 1 {
		return false
	}
	declaration := symbol.Declarations()[0]
	if declaration.Kind != ast.KindFunctionDeclaration || declaration.Body() == nil || visiting[declaration] {
		return false
	}
	// The same test a checked predicate's direct call passes: the callee is the declaration itself, by
	// its bare name or as a member of an object that is only a namespace or module, never a value that
	// holds it.
	if !verifier.lowering.directPredicateCallee(callee, declaration) {
		return false
	}
	signature := verifier.lowering.checker.GetSignatureFromDeclaration(declaration)
	if signature == nil ||
		verifier.lowering.checker.GetReturnTypeOfSignature(signature).Flags()&checker.TypeFlagsNever == 0 {
		return false
	}
	visiting[declaration] = true
	proved := verifier.neverStatement(declaration.Body(), visiting)
	delete(visiting, declaration)
	return proved
}

func (verifier *predicateVerifier) neverStatement(node *ast.Node, visiting map[*ast.Node]bool) bool {
	switch node.Kind {
	case ast.KindThrowStatement:
		return true
	case ast.KindExpressionStatement:
		return verifier.neverCall(node.AsExpressionStatement().Expression, visiting)
	case ast.KindReturnStatement:
		expression := node.AsReturnStatement().Expression
		return expression != nil && verifier.neverCall(expression, visiting)
	case ast.KindIfStatement:
		branch := node.AsIfStatement()
		return branch.ElseStatement != nil &&
			verifier.neverStatement(branch.ThenStatement, visiting) &&
			verifier.neverStatement(branch.ElseStatement, visiting)
	case ast.KindBlock:
		for _, statement := range node.AsBlock().Statements.Nodes {
			if verifier.neverStatement(statement, visiting) {
				return true
			}
			if predicateNormalExit(statement) {
				return false
			}
		}
	}
	return false
}
