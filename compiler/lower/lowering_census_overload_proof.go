package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

func (lowering *lowering) censusHasUndefined(proven *checker.Type) bool {
	if proven.Flags()&checker.TypeFlagsUndefined != 0 {
		return true
	}
	if proven.Flags()&checker.TypeFlagsUnion == 0 {
		return false
	}
	for _, member := range proven.Types() {
		if member.Flags()&checker.TypeFlagsUndefined != 0 {
			return true
		}
	}
	return false
}

// Presence checks are sufficient only when all present members already satisfy
// the promise. They must not bless a brand or a mutable representation change.
func (lowering *lowering) censusNullableOverloadResult(produced, promised *checker.Type) bool {
	concreteProduced, concretePromised := lowering.concrete(produced), lowering.concrete(promised)
	if !lowering.censusHasUndefined(concreteProduced) || lowering.censusHasUndefined(concretePromised) {
		return false
	}
	for _, member := range concreteProduced.Types() {
		if member.Flags()&checker.TypeFlagsUndefined == 0 && !lowering.censusRelated(member, concretePromised) {
			return false
		}
	}
	return concreteProduced.Flags()&checker.TypeFlagsUnion != 0
}

// Prove every reachable return under the overload's admitted parameter types.
// Only bare parameter tests supply flow facts. A write anywhere, including a
// captured write in a nested function, disables the proof. Unknown control flow
// keeps the call-site check rather than guessing that the annotation is true.
func (lowering *lowering) censusProveOverloadResult(implementation, overload *ast.Node) bool {
	return lowering.censusReturnProof(implementation, overload, nil, nil)
}

func (lowering *lowering) censusReturnProof(
	implementation, overload *ast.Node,
	admitted []*checker.Type,
	target *checker.Type,
) bool {
	outer := lowering.typeMapper
	defer func() { lowering.typeMapper = outer }()
	sources, targets := []*checker.Type{}, []*checker.Type{}
	for index, parameter := range implementation.TypeParameters() {
		if index >= len(overload.TypeParameters()) {
			return false
		}
		sources = append(sources, lowering.checker.GetTypeAtLocation(parameter.Name()))
		targets = append(targets, lowering.checker.GetTypeAtLocation(overload.TypeParameters()[index].Name()))
	}
	if len(sources) > 0 {
		lowering.typeMapper = newTypeMapper(sources, targets)
	}
	promised := lowering.checker.GetReturnTypeOfSignature(lowering.checker.GetSignatureFromDeclaration(overload))
	if target != nil {
		promised = target
	}
	parameters := implementation.Parameters()
	initial := make([]*checker.Type, len(parameters))
	for index, parameter := range parameters {
		if !ast.IsIdentifier(parameter.Name()) ||
			parameter.AsParameterDeclaration().Initializer != nil ||
			parameter.AsParameterDeclaration().DotDotDotToken != nil {
			return false
		}
		given, _, rest, censusOverloadParameterError := lowering.censusOverloadParameter(overload.Parameters(), index)
		if censusOverloadParameterError != nil || rest {
			return false
		}
		if given == nil {
			given = lowering.checker.GetUndefinedType()
		}
		initial[index] = given
		if admitted != nil {
			initial[index] = lowering.checker.GetUndefinedType()
			if index < len(admitted) {
				initial[index] = admitted[index]
			}
		}
	}
	unchanged := true
	var scan ast.Visitor
	scan = func(node *ast.Node) bool {
		if ast.IsIdentifier(node) && ast.IsAssignmentTarget(node) {
			// A shorthand name is the property to GetSymbolAtLocation, so ({ x } = other) is found through
			// the variable it writes, or the write would go unseen and a reassigned parameter be taken for
			// the argument the overload typed.
			written := lowering.symbol(node)
			if node.Parent != nil && node.Parent.Kind == ast.KindShorthandPropertyAssignment {
				written = lowering.checker.GetShorthandAssignmentValueSymbol(node.Parent)
			}
			for _, parameter := range parameters {
				if written == lowering.symbol(parameter.Name()) {
					unchanged = false
				}
			}
		}
		node.ForEachChild(scan)
		return false
	}
	implementation.Body().ForEachChild(scan)
	if !unchanged {
		return false
	}
	narrowed := func(index int, flow *ast.FlowNode) *checker.Type {
		parameter := parameters[index]
		declared := lowering.checker.GetTypeAtLocation(parameter.Name())
		return lowering.concrete(
			predicateFlowType(lowering.checker, parameter.Name(), declared, initial[index], implementation, flow),
		)
	}
	reachable := func(flow *ast.FlowNode) bool {
		for index := range parameters {
			if narrowed(index, flow).Flags()&checker.TypeFlagsNever != 0 {
				return false
			}
		}
		return true
	}
	returned := func(expression *ast.Node, flow *ast.FlowNode) bool {
		if !reachable(flow) {
			return true
		}
		if expression == nil {
			return lowering.censusRelated(lowering.checker.GetUndefinedType(), promised)
		}
		bare := ast.SkipParentheses(expression)
		if ast.IsIdentifier(bare) {
			for index, parameter := range parameters {
				if lowering.symbol(bare) == lowering.symbol(parameter.Name()) {
					return lowering.censusRelated(narrowed(index, flow), promised)
				}
			}
			// Local aliases can be rebound by a call; they are not flow evidence.
			if lowering.symbol(bare) != lowering.checker.GetUndefinedSymbol() {
				return false
			}
		}
		if predicateEffects(bare) {
			return false
		}
		return lowering.censusRelated(lowering.checker.GetTypeAtLocation(bare), promised)
	}
	var statement func(*ast.Node, []*ast.FlowNode) ([]*ast.FlowNode, bool)
	statement = func(node *ast.Node, flows []*ast.FlowNode) ([]*ast.FlowNode, bool) {
		if len(flows) > 256 {
			return nil, false
		}
		if len(flows) == 0 {
			// No path under this overload's parameters reaches it, so nothing in it runs (#z5d0jye step 2b).
			return nil, true
		}
		// A cast or a non-null assertion is refused in any statement a path reaches, where it could type a
		// value the proof reads: a return, a local a return names, a test. One in code no path reaches is
		// never evaluated, as tsc's getSupportedExtensions has past its first return (Correctness's census of
		// step 2).
		switch node.Kind {
		case ast.KindExpressionStatement, ast.KindVariableStatement, ast.KindReturnStatement:
			if censusHoldsCast(node) {
				return nil, false
			}
		case ast.KindIfStatement:
			if censusHoldsCast(node.AsIfStatement().Expression) {
				return nil, false
			}
		}
		switch node.Kind {
		case ast.KindBlock:
			reached := flows
			for _, child := range node.AsBlock().Statements.Nodes {
				var ok bool
				reached, ok = statement(child, reached)
				if !ok {
					return nil, false
				}
			}
			return reached, true
		case ast.KindIfStatement:
			branch := node.AsIfStatement()
			if !lowering.censusTrustedTest(branch.Expression, parameters, initial) {
				return nil, false
			}
			then, otherwise := []*ast.FlowNode{}, []*ast.FlowNode{}
			for _, flow := range flows {
				for _, truth := range []bool{true, false} {
					path := predicateBranch(predicateFlowPath{flow: flow}, branch.Expression, truth).flow
					if reachable(path) {
						if truth {
							then = append(then, path)
						} else {
							otherwise = append(otherwise, path)
						}
					}
				}
			}
			then, ok := statement(branch.ThenStatement, then)
			if !ok {
				return nil, false
			}
			if branch.ElseStatement != nil {
				otherwise, ok = statement(branch.ElseStatement, otherwise)
				if !ok {
					return nil, false
				}
			}
			return append(then, otherwise...), true
		case ast.KindReturnStatement:
			for _, flow := range flows {
				if !returned(node.AsReturnStatement().Expression, flow) {
					return nil, false
				}
			}
			return nil, true
		case ast.KindThrowStatement:
			return nil, true
		case ast.KindExpressionStatement, ast.KindVariableStatement, ast.KindEmptyStatement:
			return flows, true
		}
		return nil, false
	}
	remaining, ok := statement(implementation.Body(), []*ast.FlowNode{{Flags: ast.FlowFlagsStart}})
	if !ok {
		return false
	}
	for _, flow := range remaining {
		if !returned(nil, flow) {
			return false
		}
	}
	return true
}

// censusHoldsCast says whether node holds a cast or a non-null assertion anywhere, a nested function's
// body included.
func censusHoldsCast(node *ast.Node) bool {
	if node == nil {
		return false
	}
	found := false
	var visit ast.Visitor
	visit = func(child *ast.Node) bool {
		if child.Kind == ast.KindAsExpression ||
			child.Kind == ast.KindTypeAssertionExpression ||
			child.Kind == ast.KindNonNullExpression {
			found = true
			return true
		}
		return child.ForEachChild(visit)
	}
	if visit(node) {
		return true
	}
	return found
}

// censusTrustedTest says whether censusReturnProof may take an if's test as flow evidence. The branch
// types stay the checker's own narrowing of the whole test (predicateBranch), so a test is trusted only
// when every leaf narrows soundly or narrows nothing: a tree of !, &&, || and parentheses over a bare
// parameter compared with a literal by === or !==, a bare parameter by truthiness, or a parameter's
// length compared with a number literal where every member of every type the proof starts the parameter
// from has a length that is exactly number (censusLengthPlain). A call, in, instanceof or a user predicate stops the
// proof, and a write inside the test is the body's, which the proof's scan already refuses (#z5d0jye step 2,
// tsc's getSupportedExtensions and concatenate). predicateFlowProof.check (predicate_flow_proof.go) walks the same
// tree for a predicate's body proof over its own leaves.
func (lowering *lowering) censusTrustedTest(test *ast.Node, parameters []*ast.Node, initial []*checker.Type) bool {
	bare := ast.SkipParentheses(test)
	parameterOf := func(node *ast.Node) int {
		operand := ast.SkipParentheses(node)
		for index, parameter := range parameters {
			proof := predicateFlowProof{lowering: lowering, parameter: parameter}
			if proof.reference(operand) {
				return index
			}
		}
		return -1
	}
	switch bare.Kind {
	case ast.KindIdentifier:
		return parameterOf(bare) >= 0
	case ast.KindPrefixUnaryExpression:
		unary := bare.AsPrefixUnaryExpression()
		return unary.Operator == ast.KindExclamationToken &&
			lowering.censusTrustedTest(unary.Operand, parameters, initial)
	case ast.KindBinaryExpression:
		binary := bare.AsBinaryExpression()
		switch binary.OperatorToken.Kind {
		case ast.KindAmpersandAmpersandToken, ast.KindBarBarToken:
			return lowering.censusTrustedTest(binary.Left, parameters, initial) &&
				lowering.censusTrustedTest(binary.Right, parameters, initial)
		case ast.KindEqualsEqualsEqualsToken, ast.KindExclamationEqualsEqualsToken:
			for _, parameter := range parameters {
				proof := predicateFlowProof{lowering: lowering, parameter: parameter}
				if proof.reference(ast.SkipParentheses(binary.Left)) && proof.literal(binary.Right) ||
					proof.reference(ast.SkipParentheses(binary.Right)) && proof.literal(binary.Left) {
					return true
				}
			}
			starts := func(index int) []*checker.Type {
				return []*checker.Type{lowering.checker.GetTypeAtLocation(parameters[index].Name()), initial[index]}
			}
			return lowering.censusLengthLeaf(binary.Left, binary.Right, parameterOf, starts) ||
				lowering.censusLengthLeaf(binary.Right, binary.Left, parameterOf, starts)
		}
	}
	return false
}

// censusLengthLeaf says whether side reads a parameter's length and other is a number literal, where
// every member of the parameter's declared type has a length that is plain number. The checker narrows
// by length only where length is a discriminant, a member's length with a literal part (a tuple, or an
// object like { length: 1 }), so this leaf narrows nothing the proof reads (Lower's read on #z5d0jye).
// Both the declared type and the type the proof starts from are judged, since the narrowing runs from
// the overload's parameter or the call's argument (initial), and tsc judges a discriminant on that flow
// type when it's a union that isn't a subset of the declared type (checker.ts
// getDiscriminantPropertyAccess), so an overload's tuple union narrows by length over an array
// implementation (Lower's must on 1fdc8083).
// p?.length narrows p and isn't this leaf.
func (lowering *lowering) censusLengthLeaf(
	side, other *ast.Node,
	parameterOf func(*ast.Node) int,
	starts func(int) []*checker.Type,
) bool {
	bareSide, bareOther := ast.SkipParentheses(side), ast.SkipParentheses(other)
	if bareSide.Kind != ast.KindPropertyAccessExpression || bareOther.Kind != ast.KindNumericLiteral {
		return false
	}
	access := bareSide.AsPropertyAccessExpression()
	if access.QuestionDotToken != nil || !ast.IsIdentifier(access.Name()) || access.Name().Text() != "length" {
		return false
	}
	index := parameterOf(access.Expression)
	if index < 0 {
		return false
	}
	for _, start := range starts(index) {
		if !lowering.censusLengthPlain(start, 0) {
			return false
		}
	}
	return true
}

// censusLengthPlain says whether every member of of, through unions, intersections and a type
// parameter's constraint, has a length whose type is exactly number. A nullish member has no length to
// narrow by. Anything it can't read fails closed.
func (lowering *lowering) censusLengthPlain(of *checker.Type, depth int) bool {
	if of == nil || depth > 16 {
		return false
	}
	switch {
	case of.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsNull) != 0:
		return true
	case of.Flags()&checker.TypeFlagsTypeParameter != 0:
		return lowering.censusLengthPlain(lowering.checker.GetBaseConstraintOfType(of), depth+1)
	case of.Flags()&checker.TypeFlagsUnion != 0:
		for _, member := range of.Types() {
			if !lowering.censusLengthPlain(member, depth+1) {
				return false
			}
		}
		return len(of.Types()) > 0
	case of.Flags()&checker.TypeFlagsIntersection != 0:
		found := false
		for _, part := range of.Types() {
			if lowering.checker.GetPropertyOfType(part, "length") == nil {
				continue
			}
			if !lowering.censusLengthPlain(part, depth+1) {
				return false
			}
			found = true
		}
		return found
	}
	property := lowering.checker.GetPropertyOfType(of, "length")
	return property != nil && lowering.checker.GetTypeOfSymbol(property).Flags() == checker.TypeFlagsNumber
}

// The checker retains the overload's declared result even when every admitted
// return is undefined. JSON needs no container metadata for that proven case,
// but still evaluates the original call, including its arguments and effects.
func (lowering *lowering) censusCallReturnsUndefined(node *ast.Node) bool {
	bare := ast.SkipParentheses(node)
	if bare.Kind != ast.KindCallExpression {
		return false
	}
	call := bare.AsCallExpression()
	if !ast.IsIdentifier(ast.SkipParentheses(call.Expression)) {
		return false
	}
	resolved := lowering.checker.GetResolvedSignature(bare)
	if resolved == nil || resolved.Declaration() == nil {
		return false
	}
	overload := resolved.Declaration()
	implementation := lowering.censusImplementation(overload)
	if implementation == nil {
		return false
	}
	admitted := make([]*checker.Type, len(call.Arguments.Nodes))
	for index, argument := range call.Arguments.Nodes {
		if argument.Kind == ast.KindSpreadElement {
			return false
		}
		admitted[index] = lowering.checker.GetTypeAtLocation(argument)
		if admitted[index].Flags()&checker.TypeFlagsUndefined == 0 {
			return false
		}
	}
	return lowering.censusReturnProof(implementation, overload, admitted, lowering.checker.GetUndefinedType())
}
