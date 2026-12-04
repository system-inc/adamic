package lower

import (
	"errors"
	"fmt"
	"strings"
	_ "unsafe"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/microsoft/TypeScript/tsc/shim/scanner"
)

// As in lowering_instantiate.go, this calls the pinned checker's own implementation until its shim
// exports it. The annotation is a claimed postcondition, never a flow fact. The flow nodes below contain
// only checks independently trusted by Adamic, not assertion calls or assignments.
//
// Unsafe: this declaration is getFlowTypeOfReferenceEx's own signature in the checker go.work pins, its receiver
// first, and the checker answers by walking the flow nodes it's handed back from flow.
//
//go:linkname predicateFlowType github.com/microsoft/TypeScript/tsc/internal/checker.(*Checker).getFlowTypeOfReferenceEx
func predicateFlowType(
	receiver *checker.Checker,
	reference *ast.Node,
	declared, initial *checker.Type,
	container *ast.Node,
	flow *ast.FlowNode,
) *checker.Type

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

func (lowering *lowering) proveFlowPredicate(node *ast.Node) error {
	if lowering.censusPredicateMarkerContract(node) {
		return nil
	}
	annotation := node.AsTypePredicateNode()
	function := node.Parent
	if !ast.IsFunctionLike(function) || function.Body() == nil || annotation.ParameterName.Kind != ast.KindIdentifier {
		return (&predicateFlowProof{lowering: lowering}).refused(node, "there is no body proving this parameter")
	}
	var parameter *ast.Node
	for _, candidate := range function.Parameters() {
		if ast.IsIdentifier(candidate.Name()) && candidate.Name().Text() == annotation.ParameterName.Text() {
			parameter = candidate
			break
		}
	}
	proof := &predicateFlowProof{
		lowering:  lowering,
		function:  function,
		parameter: parameter,
		assertion: annotation.AssertsModifier != nil,
	}
	if parameter == nil ||
		parameter.AsParameterDeclaration().Initializer != nil ||
		parameter.AsParameterDeclaration().DotDotDotToken != nil {
		return proof.refused(node, "the predicate must name an unchanged plain parameter")
	}
	proof.declared = lowering.checker.GetTypeAtLocation(parameter.Name())
	if annotation.Type != nil {
		proof.target = lowering.checker.GetTypeFromTypeNode(annotation.Type)
	} else {
		// asserts cond is accepted only for a boolean parameter, with a proven true postcondition.
		if proof.declared.Flags()&checker.TypeFlagsBooleanLike == 0 {
			return proof.refused(node, "asserts cond needs a boolean parameter")
		}
		proof.target = predicateTrueType(lowering.checker)
	}
	// A rebinding changes the value being tested, not the caller's argument. Include writes in
	// nested closures, even if the checker happens to retain a narrowing across their calls.
	var changed *ast.Node
	var visit ast.Visitor
	visit = func(current *ast.Node) bool {
		if current.Kind == ast.KindIdentifier &&
			lowering.valueSymbol(current) == lowering.symbol(parameter.Name()) &&
			ast.IsAssignmentTarget(current) {
			changed = current
		}
		current.ForEachChild(visit)
		return false
	}
	function.Body().ForEachChild(visit)
	if changed != nil {
		return proof.refused(changed, "the predicate parameter is assigned")
	}
	return proof.proveBody(node)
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
		!checker.Checker_isTypeIdenticalTo(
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
		!checker.Checker_isTypeIdenticalTo(proof.lowering.checker, narrowed, proof.target) ||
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
		if symbol != nil && symbol.Flags&ast.SymbolFlagsAlias != 0 {
			symbol = proof.lowering.checker.GetAliasedSymbol(symbol)
		}
		return symbol != nil && symbol.Flags&ast.SymbolFlagsClass != 0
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

// typePredicateRefusal checks a type predicate and prunes it: the walk's later rules never see one,
// and never enter it.
func (lowering *lowering) typePredicateRefusal(node *ast.Node) (bool, error) {
	if node.Kind != ast.KindTypePredicate {
		return false, nil
	}
	return true, lowering.predicateRefusal(node)
}

func init() {
	refusalRules.registerPruning(500, "typePredicateRefusal", (*lowering).typePredicateRefusal)
}

// The flow verifier keeps main's literal and nominal proofs. Body summaries add
// verified helpers and truthiness assertions; tag-only facts use checked views.
func (lowering *lowering) predicateRefusal(node *ast.Node) error {
	if node.Parent.Kind == ast.KindFunctionDeclaration &&
		node.Parent.Body() == nil &&
		lowering.censusImplementation(node.Parent) != nil {
		if lowering.checkedAssertionSource(node) ||
			lowering.predicateOverloadProven(lowering.censusImplementation(node.Parent), node.Parent) {
			return nil
		}
		return predicateFailure(lowering, node, "the overload implementation does not prove both directions")
	}
	if lowering.predicateParameter(node) != nil {
		return nil
	}
	if lowering.checkedFunctionTypeClaim(node) {
		return nil // Every call through it checks the claim it resolved to (predicates_function_type.go).
	}
	original := lowering.proveFlowPredicate(node)
	if original == nil {
		return nil
	}
	proof, provePredicateError := lowering.provePredicate(node)
	if provePredicateError != nil {
		if lowering.checkedAssertionSource(node) &&
			node.Parent.Kind == ast.KindFunctionDeclaration &&
			node.Parent.Body() != nil {
			return nil // Every direct call validates this claim; other calls stay refused.
		}
		if lowering.checkedPredicateClosure(node.Parent) {
			return nil // The closure checks its own claim at each return (#1w5bve2).
		}
		// A tag that can lie is the reason worth naming, whichever prover met it. In .a the body prover asks
		// the closed question of the parameter's type (rulings.md:142 as amended, predicateTagDomainRefusal),
		// so its reason is the finer one there, and it names the fix the ruling owes (#tvw1zkp). A target
		// with an optional field is refused in .a over any parameter, closed or not, so that reason comes
		// first: :142's fix, a closed union, would meet it next.
		var flow *Refused
		var body *Refused
		if errors.As(provePredicateError, &body) && body.lyingTag != "" && (!errors.As(original, &flow) ||
			flow.lyingTag == "" ||
			strings.HasSuffix(lowering.program.FileName(ast.GetSourceFileOfNode(node)), ".a")) {
			if claimed := node.AsTypePredicateNode().Type; claimed != nil &&
				strings.HasSuffix(lowering.program.FileName(ast.GetSourceFileOfNode(node)), ".a") {
				target := lowering.checker.GetTypeAtLocation(claimed)
				members := []*checker.Type{target}
				if target.Flags()&checker.TypeFlagsUnion != 0 {
					members = target.Types()
				}
				for _, member := range members {
					if optional := lowering.predicateOptionalFieldRefusal(node, member); optional != nil {
						return optional
					}
				}
			}
			return body
		}
		return original
	}
	if proof.TaggedView {
		target := lowering.checker.GetTypeAtLocation(node.AsTypePredicateNode().Type)
		// The claimed parameter's type is what the view's value had before it, or none.
		var source *checker.Type
		if node.Parent.Type() == node {
			if parameter := lowering.checkedPredicateClaimed(node.Parent); parameter != nil {
				source = lowering.checker.GetTypeAtLocation(parameter.Name())
			}
		}
		members := []*checker.Type{target}
		if target.Flags()&checker.TypeFlagsUnion != 0 {
			members = target.Types()
		}
		for _, member := range members {
			if optional := lowering.predicateOptionalFieldRefusal(node, member); optional != nil {
				return optional
			}
			// A body proven by its tag alone leaves the layout to the view: this registration serves
			// a tag-proven predicate wherever no checked call wraps it. A checked call registers the
			// same view in predicateMembership, so neither alone is guarded by a test (#k1t2wp9).
			if _, viewError := lowering.view(node, nil, source, member); viewError != nil {
				return viewError
			}
			// The value enters the view wherever a caller's read is narrowed to it (view_widened.go).
			lowering.viewSources[len(lowering.viewSources)-1].narrows = true
		}
	}
	return nil
}

// predicateOptionalFieldRefusal refuses a tag-proven predicate whose target member has an optional field. In
// .ts the view checks an optional field where it's read (#1yr7rdh), and a write to one through the view is
// NotYet, never an unchecked store (#mr87ptk): absent reads undefined, and present is checked like any
// field. .a needs proof, and keeps the refusal, which names the field rather than the return (#1w5bve2,
// Adamic's condition 5).
func (lowering *lowering) predicateOptionalFieldRefusal(node *ast.Node, member *checker.Type) *Refused {
	for _, property := range lowering.checker.GetPropertiesOfType(member) {
		if property.Flags&ast.SymbolFlagsOptional != 0 && !lowering.checkedAssertionSource(node) {
			what := "a tag-proven predicate whose target has an optional field (" +
				property.Name +
				" on " +
				lowering.checker.TypeToString(member) +
				") that the view can't check"
			return &Refused{
				Where: lowering.program.Where(node),
				What:  what,
				Fix:   "make the field required, or return a boolean and narrow at the caller (adamic/no-type-predicate)",
			}
		}
	}
	return nil
}

// A signature on a plain function parameter is an argument contract. The call
// visitor proves the actual function body before admitting any invocation. Live
// contracts also need a closed set of direct callers; an uncalled declaration or
// an escaped function value supplies no producer proof for its callback.
func (lowering *lowering) predicateParameter(node *ast.Node) *ast.Node {
	signature := node.Parent
	if signature == nil ||
		signature.Kind != ast.KindFunctionType ||
		signature.Parent == nil ||
		signature.Parent.Kind != ast.KindParameter {
		return nil
	}
	parameter := signature.Parent
	if parameter.AsParameterDeclaration().Initializer != nil ||
		parameter.AsParameterDeclaration().DotDotDotToken != nil {
		return nil
	}
	function := parameter.Parent
	written := parameter.Type()
	if function.Kind == ast.KindFunctionDeclaration && function.Body() == nil {
		parameter, written = lowering.overloadImplementationParameter(function, parameter)
		if parameter == nil {
			return nil
		}
		function = parameter.Parent
	}
	if !ast.IsFunctionLike(function) || function.Body() == nil {
		return nil
	}
	// A producer's parameter is never trusted by collecting the predicates its callers pass: one carried in
	// a value breaks that collection, so a call through it keeps its check wherever trust is asked
	// (predicate_producers.go, Language's condition on #fx9waqy).
	if lowering.predicateProducerReturns(function) != nil {
		return nil
	}
	symbol := lowering.checker.GetSymbolAtLocation(parameter.Name())
	changed := false
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindIdentifier && lowering.valueSymbol(node) == symbol && ast.IsAssignmentTarget(node) {
			changed = true
		}
		node.ForEachChild(visit)
		return false
	}
	function.Body().ForEachChild(visit)
	if changed {
		return nil
	}
	// A bodyless overload's callback predicate is not the implementation's contract when the
	// implementation takes an ordinary boolean callback, alone or as each element of a rest, as core.ts's
	// or does (#1w5bve2): the body holds the callback as a plain type, so it can't narrow through a claim
	// its type doesn't carry, and the overload's result predicate stays R-T80's checked closure
	// (checkedFunctionTypeClaim). This proves nothing about a predicate's own body, where the verifier
	// still refuses a rest parameter (rulings.md:135).
	if signature.Parent != parameter && plainCallbackType(written) {
		return parameter
	}
	if !lowering.predicateCallbackCallers(function, symbol) {
		return nil
	}
	return parameter
}

// overloadImplementationParameter is where parameter, one of overload's, lands in overload's
// implementation: the implementation's parameter declaration holding it, and the type that declaration
// holds it as, written (#1w5bve2). predicateParameter and checkedFunctionTypeClaim both read it, so the
// two can't map an overload's parameter apart. Before the implementation's rest, or with none, it's the
// parameter at the same index and its written type. At or past a rest, it's the rest and the written
// type of the one argument landing there (overloadRestElement): core.ts's or takes f1, f2 and f3 in
// `...fs: ((...args: T) => U)[]`. Anything else is nil for both, so its claim stays refused: the
// overload's own rest, which spans a run of arguments rather than one, and an index past the end of an
// implementation with no rest, where nothing holds the argument.
func (lowering *lowering) overloadImplementationParameter(
	overload, parameter *ast.Node,
) (implemented, written *ast.Node) {
	implementation := lowering.censusImplementation(overload)
	if implementation == nil || parameter.AsParameterDeclaration().DotDotDotToken != nil {
		return nil, nil
	}
	// A this parameter is in Parameters() without being an argument a call passes, so an argument's
	// position is counted past it, on each side alone: an overload declaring `this: void` over an
	// implementation that doesn't, or the reverse, would otherwise judge each argument against its
	// neighbor (Language's attack on 4df2fed1; the index loops this replaces did the same).
	index := -1
	for position, candidate := range overloadArguments(overload) {
		if candidate == parameter {
			index = position
		}
	}
	if index < 0 {
		return nil, nil
	}
	for position, candidate := range overloadArguments(implementation) {
		if candidate.AsParameterDeclaration().DotDotDotToken != nil {
			// A rest is the last parameter, so every index from its position on lands in it.
			if element := overloadRestElement(candidate.Type(), index-position); element != nil {
				return candidate, element
			}
			return nil, nil
		}
		if position == index {
			return candidate, candidate.Type()
		}
	}
	return nil, nil
}

// overloadArguments is function's parameters that a call passes arguments to: all of them but a leading
// this parameter, which names the receiver and takes no argument.
func overloadArguments(function *ast.Node) []*ast.Node {
	parameters := function.Parameters()
	if len(parameters) > 0 && ast.IsIdentifier(parameters[0].Name()) && parameters[0].Name().Text() == "this" {
		return parameters[1:]
	}
	return parameters
}

// overloadRestElement is the written type of the argument at offset within a rest written as rest, or nil
// where what's written doesn't say it alone (#1w5bve2).
func overloadRestElement(rest *ast.Node, offset int) *ast.Node {
	if rest == nil {
		return nil
	}
	unwrapped := ast.SkipTypeParentheses(rest)
	switch unwrapped.Kind {
	case ast.KindArrayType:
		// Every argument from the rest on is an element of X[], whatever its position. An array of function
		// types is written in parentheses, ((x: N) => boolean)[], so the element is read through them, as
		// checkedFunctionTypeClaim's test for a function type needs.
		return ast.SkipTypeParentheses(unwrapped.AsArrayTypeNode().ElementType)
	case ast.KindTupleType:
		// A tuple holds each argument at its own position, so the type is that position's, never one
		// merged across the tuple. Past the tuple's end no argument lands.
		elements := unwrapped.AsTupleTypeNode().Elements
		if elements == nil || offset >= len(elements.Nodes) {
			return nil
		}
		// An optional element is one a call can leave out, so the body holds it as the element or
		// undefined, which isn't what's written. A rest element spans a run of arguments, so from it on
		// an argument's index is no longer its element's position. Either one up to offset fails closed.
		for _, element := range elements.Nodes[:offset+1] {
			if element.Kind == ast.KindOptionalType || element.Kind == ast.KindRestType {
				return nil
			}
			if element.Kind == ast.KindNamedTupleMember && (element.AsNamedTupleMember().DotDotDotToken != nil ||
				element.AsNamedTupleMember().QuestionToken != nil) {
				return nil
			}
		}
		element := elements.Nodes[offset]
		if element.Kind == ast.KindNamedTupleMember {
			return ast.SkipTypeParentheses(element.AsNamedTupleMember().Type)
		}
		return ast.SkipTypeParentheses(element)
	}
	// Every other rest fails closed. A reference such as Array<X> names its element through a type
	// argument of a name that can be shadowed or aliased, and a type parameter holds whatever each call
	// instantiates it as, so the checker says what the body holds there, not what's written, and
	// plainCallbackType reads only what's written. A readonly array is an operator over one; reading
	// through it would be sound, but this rule was ruled on the two shapes above and waits for a program
	// that needs more.
	return nil
}

// plainCallbackType is whether written, an implementation parameter's type, is a function type
// claiming no predicate, in parentheses or not, alone or beside undefined: debug.ts's assertNode takes
// `((node: Node) => boolean) | undefined` where core.ts's filter takes `(x: T) => boolean` (#1w5bve2).
// An absent argument is never called, and a present one is exactly the function, so the body narrows
// nothing through it either way and the overload's argument keeps predicateArguments' proof. It reads
// the written type, not the checker's, so a union of callables or an alias stays out as before.
func plainCallbackType(written *ast.Node) bool {
	if written == nil {
		return false
	}
	callbackType := ast.SkipTypeParentheses(written)
	if callbackType.Kind == ast.KindUnionType {
		var defined *ast.Node
		for _, member := range callbackType.AsUnionTypeNode().Types.Nodes {
			member = ast.SkipTypeParentheses(member)
			if member.Kind == ast.KindUndefinedKeyword {
				continue
			}
			if defined != nil {
				return false
			}
			defined = member
		}
		if defined == nil {
			return false
		}
		callbackType = defined
	}
	return callbackType.Kind == ast.KindFunctionType &&
		callbackType.Type() != nil &&
		callbackType.Type().Kind != ast.KindTypePredicate
}

// Every producer is checked by predicateArguments before annotations are admitted.
// Keep that proof within direct calls, and do not let a callback escape its body.
func (lowering *lowering) predicateCallbackCallers(function *ast.Node, callback *ast.Symbol) bool {
	if function.Kind != ast.KindFunctionDeclaration ||
		!ast.IsIdentifier(function.Name()) ||
		ast.HasSyntacticModifier(function, ast.ModifierFlagsExport) {
		return false
	}
	owner := lowering.symbol(function.Name())
	if owner == nil {
		return false
	}
	found, safe := false, true
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if ast.IsIdentifier(node) && !ast.IsPartOfTypeNode(node) && !ast.IsDeclarationName(node) {
			symbol := lowering.symbol(node)
			if symbol == owner || symbol == callback {
				callee := node
				for callee.Parent != nil && callee.Parent.Kind == ast.KindParenthesizedExpression {
					callee = callee.Parent
				}
				call := callee.Parent
				safe = safe &&
					call != nil &&
					call.Kind == ast.KindCallExpression &&
					call.AsCallExpression().Expression == callee
				if symbol == owner {
					found = true
				}
			}
		}
		node.ForEachChild(visit)
		return false
	}
	for _, file := range lowering.program.Files() {
		file.AsNode().ForEachChild(visit)
	}
	return found && safe
}

// predicateArgumentsRefusal checks a call's predicate contracts again in the walk. refuse's contracts
// pass already checked every call, so this never refuses; it's kept for order.
func (lowering *lowering) predicateArgumentsRefusal(node *ast.Node) error {
	if node.Kind == ast.KindCallExpression {
		if predicateArgumentsError := lowering.predicateArguments(node); predicateArgumentsError != nil {
			return predicateArgumentsError
		}
	}
	return nil
}

func init() {
	refusalRules.register(1700, "predicateArgumentsRefusal", (*lowering).predicateArgumentsRefusal)
}

func (lowering *lowering) predicateArguments(node *ast.Node) error {
	signature := lowering.checker.GetResolvedSignature(node)
	if signature == nil {
		return nil
	}
	if overload := signature.Declaration(); overload != nil &&
		overload.Kind == ast.KindFunctionDeclaration &&
		overload.Body() == nil &&
		overload.Type() != nil &&
		overload.Type().Kind == ast.KindTypePredicate {
		if !lowering.directPredicateCallee(node.AsCallExpression().Expression, overload) {
			return lowering.notYet(node, "an indirect call of a checked predicate overload")
		}
	}
	if declaration := signature.Declaration(); declaration != nil &&
		declaration.Type() != nil &&
		declaration.Type().Kind == ast.KindTypePredicate &&
		(declaration.Body() != nil || lowering.censusImplementation(declaration) != nil) &&
		lowering.checkedAssertionSource(declaration) &&
		!lowering.checkedPredicateBodyProven(declaration.Type()) {
		callee := ast.SkipParentheses(node.AsCallExpression().Expression)
		// A call through a value calls the checked forwarder functionValue made, which checks the
		// claim's true side (#vdt9f1q); the walk owns its false side. Direct names, including
		// namespace and module qualifications, check both directions at the static call.
		named := declaration.Name() != nil && lowering.symbol(callee) == lowering.symbol(declaration.Name())
		direct := lowering.directPredicateCallee(callee, declaration)
		// A checked closure checks itself, but only a const name bound to it can hold nothing else.
		if !lowering.checkedPredicateClosureCallee(callee, declaration) &&
			(declaration.Kind != ast.KindFunctionDeclaration ||
				(!direct &&
					(named || callee.Kind == ast.KindPropertyAccessExpression && lowering.namespaceMember(callee)))) {
			return lowering.notYet(node, "an indirect call of a checked predicate")
		}
	}
	for index, parameter := range signature.Parameters() {
		contract := predicateContract(parameter)
		// A parameter whose claim is checked at every call through it takes any function of its type: a
		// lie stops at that call. A library's parameter is called where nothing checks it, so its
		// argument keeps the proof (checkedFunctionTypeClaim).
		if contract == nil || lowering.checkedFunctionTypeClaim(contract) {
			continue
		}
		// A spread at or before the parameter hands it an element no argument here is written as, so
		// nothing below would judge it: find(...args) reached find's narrowing overload with the
		// predicate raw. It stops at the spread until a spread's elements are judged.
		for _, argument := range node.AsCallExpression().Arguments.Nodes[:min(
			index+1,
			len(node.AsCallExpression().Arguments.Nodes),
		)] {
			if argument.Kind == ast.KindSpreadElement {
				return lowering.notYet(argument, "a spread argument covering a predicate parameter")
			}
		}
		if index >= len(node.AsCallExpression().Arguments.Nodes) {
			continue
		}
		if refused := lowering.predicateArgumentProof(
			parameter,
			contract,
			node.AsCallExpression().Arguments.Nodes[index],
		); refused != nil {
			return refused
		}
	}
	return nil
}

// predicateContract is the claim parameter's written type makes of the function it takes, when it's written as
// a function type claiming a predicate, or nil. predicateArguments judges an argument against it, and lowering
// reads the same contract where it builds a predicate parameter's checked closure
// (checkedPredicateParameterPassed), so the two can't judge one argument apart.
func predicateContract(parameter *ast.Symbol) *ast.Node {
	var contract *ast.Node
	for _, declaration := range parameter.Declarations {
		if declaration.Kind == ast.KindParameter &&
			declaration.Type() != nil &&
			declaration.Type().Kind == ast.KindFunctionType &&
			declaration.Type().Type() != nil &&
			declaration.Type().Type().Kind == ast.KindTypePredicate {
			contract = declaration.Type().Type()
		}
	}
	return contract
}

// predicateArgumentProof is nil when argument, passed for parameter, whose written claim is contract, proves
// that claim as the parameter's type at the call wants it, or the refusal naming the argument. A named
// function or arrow proves it by its body or checks it itself, and a call of a proven producer proves it
// as the producer's result (predicateProducerProven), whose own arguments are judged here in turn.
func (lowering *lowering) predicateArgumentProof(parameter *ast.Symbol, contract, written *ast.Node) *Refused {
	argument := ast.SkipParentheses(written)
	implementation := argument
	if argument.Kind == ast.KindIdentifier {
		symbol := lowering.symbol(argument)
		if symbol != nil {
			for _, declaration := range symbol.Declarations {
				if ast.IsFunctionLike(declaration) && declaration.Body() != nil {
					implementation = declaration
				}
				if declaration.Kind == ast.KindVariableDeclaration &&
					declaration.AsVariableDeclaration().Initializer != nil {
					implementation = ast.SkipParentheses(declaration.AsVariableDeclaration().Initializer)
				}
			}
		}
	}
	failure := func() *Refused {
		file := ast.GetSourceFileOfNode(argument)
		text := file.Text()[scanner.GetTokenPosOfNode(argument, file, false):argument.End()]
		return &Refused{
			Where: lowering.program.Where(argument),
			What: "an unproven predicate argument for parameter " +
				parameter.Name +
				" (argument " +
				fmt.Sprintf("%q", text) +
				")",
			Fix: "pass a named function or arrow whose body proves both predicate branches; return a boolean and narrow at the caller (adamic/no-type-predicate)",
		}
	}
	// An optional parameter's type is the function or undefined, which has no call signature of its
	// own. An absent argument is never called, and a present one is exactly the function, so the
	// claim to prove is the function's (getParseTreeNode's nodeTest, #1w5bve2).
	calls := lowering.checker.GetSignaturesOfType(
		lowering.withoutUndefined(lowering.checker.GetTypeOfSymbol(parameter)),
		checker.SignatureKindCall,
	)
	var target *checker.Type
	if len(calls) == 1 {
		if predicate := predicateOfSignature(lowering.checker, calls[0]); predicate != nil {
			target = predicate.Type()
		}
	}
	if contract.AsTypePredicateNode().Type == nil || target == nil {
		return failure()
	}
	// A predicate parameter proves nothing: whatever its caller passed is behind it. In .ts, where the
	// program takes a narrowing predicate, it's passed as its checked closure, which lowering builds at
	// this site (checkedPredicateParameterValue, #jqf1drp under rulings.md:140's #vdt9f1q): it checks
	// the parameter's own claim on every true answer it hands on, as tsc's getFirstJSDocTag hands its
	// predicate to core.ts's find. In .a it stays refused, naming the fix.
	if parameter := lowering.predicateParameterArgument(argument); parameter != nil {
		if lowering.checkedPredicateParameterSite(contract, parameter) {
			// Admitted only for the closure, so checkCheckedPredicateParameters stops it wherever
			// lowering passed it another way.
			if lowering.predicateParametersAdmitted == nil {
				lowering.predicateParametersAdmitted = map[*ast.Node]bool{}
			}
			lowering.predicateParametersAdmitted[argument] = true
			return nil
		}
		refused := failure()
		if !lowering.checkedAssertionSource(argument) {
			refused.What += ": a parameter carries no proof of its claim"
			refused.Fix = "prove it with a named predicate whose body proves both branches, passed directly, or return a boolean and narrow at the caller (adamic/no-type-predicate)"
		}
		return refused
	}
	if argument.Kind == ast.KindCallExpression {
		if !lowering.predicateProducerProven(argument, target) {
			return failure()
		}
		return nil
	}
	if !ast.IsFunctionLike(implementation) ||
		implementation.Body() == nil ||
		(implementation.Type() != nil && implementation.Type().Kind != ast.KindTypePredicate) {
		return failure()
	}
	if argument.Kind == ast.KindIdentifier && lowering.assignedSymbol(lowering.symbol(argument)) {
		return failure()
	}
	if implementation.Type() == nil {
		if argument == implementation {
			if claim := lowering.checkedInferredArrowSlot(
				argument,
			); claim != nil && checker.Checker_isTypeIdenticalTo(lowering.checker, claim.Type(), target) {
				return nil
			}
		}
		if !lowering.proveInferredPredicate(implementation, target) {
			return failure()
		}
	} else {
		annotation := implementation.Type().AsTypePredicateNode()
		if annotation.Type == nil ||
			!checker.Checker_isTypeIdenticalTo(
				lowering.checker,
				lowering.checker.GetTypeAtLocation(annotation.Type),
				target,
			) {
			return failure()
		}
		// A checked predicate passed by name is its checked forwarder (functionValue), which
		// checks this claim's true side at every call through it (#vdt9f1q).
		// An arrow or function expression is itself the value, and checks its claim at each return.
		if !lowering.checkedPredicateArgumentProven(implementation.Type()) &&
			!(argument.Kind == ast.KindIdentifier && lowering.checkedPredicateDeclaration(implementation)) &&
			!lowering.checkedPredicateClosure(implementation) {
			refused := failure()
			var proof *Refused
			if predicateRefusalError := lowering.predicateRefusal(
				implementation.Type(),
			); errors.As(predicateRefusalError, &proof) && proof.lyingTag != "" {
				refused.What += ": " + proof.lyingTag
			}
			return refused
		}
	}
	return nil
}

// The pinned checker resolves a predicate's target under overload type arguments.
// This recovers the claim to validate; it never supplies a body-proof fact.
//
// Unsafe: this declaration is getTypePredicateOfSignature's own signature in the checker go.work pins, its
// receiver first, and the checker answers from the predicate it resolves and caches on the signature.
//
//go:linkname predicateOfSignature github.com/microsoft/TypeScript/tsc/internal/checker.(*Checker).getTypePredicateOfSignature
func predicateOfSignature(receiver *checker.Checker, signature *checker.Signature) *checker.TypePredicate

// Keep reference identity aligned with the pinned checker's flow analysis,
// including dotted/indexed spellings and stable computed indices.
//
// Unsafe: this declaration is isMatchingReference's own signature in the checker go.work pins, its receiver
// first, and the checker answers by reading the two nodes alone.
//
//go:linkname predicateMatchingReference github.com/microsoft/TypeScript/tsc/internal/checker.(*Checker).isMatchingReference
func predicateMatchingReference(receiver *checker.Checker, source, target *ast.Node) bool

// assignedSymbol says whether any identifier in the program that resolves to symbol (nil included) is an assignment
// target. predicateArguments asked it for every identifier passed as a predicate argument, and each ask walked every
// file of the program: 24.9% of the meter's latent step on tsc's 79 files once predicate proof was memoized (#pv935yw).
// The answer is the program's and the checker's alone, so one walk collects every assigned symbol into
// l.assignedSymbols the first time it's asked, and nothing invalidates it.
func (lowering *lowering) assignedSymbol(symbol *ast.Symbol) bool {
	if lowering.assignedSymbols == nil {
		lowering.assignedSymbols = map[*ast.Symbol]bool{}
		var writes ast.Visitor
		writes = func(node *ast.Node) bool {
			if node.Kind == ast.KindIdentifier && ast.IsAssignmentTarget(node) {
				lowering.assignedSymbols[lowering.valueSymbol(node)] = true
			}
			node.ForEachChild(writes)
			return false
		}
		for _, file := range lowering.program.Files() {
			file.AsNode().ForEachChild(writes)
		}
	}
	return lowering.assignedSymbols[symbol]
}
