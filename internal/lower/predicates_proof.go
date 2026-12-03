package lower

import (
	"fmt"
	"slices"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
)

// A tag proof certifies membership in the tag set only. Admission must preserve
// a checked view for the target's remaining fields; this is not a shape proof.
type predicateProof struct{ TaggedView bool }

type predicateTruth uint8

const (
	predicateTrue   predicateTruth = 1
	predicateFalse  predicateTruth = 2
	predicateEither predicateTruth = 3
)

type predicateVerifier struct {
	l          *lowering
	field      string
	truthiness bool
	cells      []string
	summaries  map[*ast.Node][]predicateTruth
	// target is the predicate verify is proving, and closedDomain whether its file is .a, where a tag test
	// proves the target's layout only over a parameter type closed by construction (rulings.md:142 as
	// amended, #tvw1zkp; predicateTagDomainRefusal).
	target       *checker.Type
	closedDomain bool
}

type predicatePath struct {
	cell   int
	locals map[*ast.Symbol]predicateTruth
}

func predicateFailure(lowering *lowering, node *ast.Node, path string) *Refused {
	where := ""
	if node != nil {
		where = lowering.program.Where(node)
	}
	return &Refused{
		Where: where,
		What:  "an unproven type predicate",
		Fix:   path + "; return a boolean and narrow at the caller (adamic/no-type-predicate)",
	}
}

// A comparison on a tag that can lie proves nothing about the layout (#drwm5pj), so neither prover
// takes it as proof of a member type.
func predicateTagHazardReason(field string, hazard enumTagHazard) string {
	if hazard == enumTagSharedValueHazard {
		return "the comparison of " +
			field +
			" proves nothing about the layout, since tags from different numeric enums share a value"
	}
	return "the comparison of " +
		field +
		" proves nothing about the layout, since a member whose " +
		field +
		" is an open numeric enum can hold that value"
}

// provePredicate starts with no helper facts. Only independently verified bodies
// become summaries. Iteration terminates when no new body can be discharged;
// cycles and opaque calls never acquire a summary from their annotations.
func (lowering *lowering) provePredicate(node *ast.Node) (predicateProof, error) {
	proof := predicateProof{}
	if node == nil ||
		node.Kind != ast.KindTypePredicate ||
		node.Parent == nil ||
		!ast.IsFunctionLike(node.Parent) ||
		node.Parent.Body() == nil {
		return proof, predicateFailure(lowering, node, "no implementation body proves a return path")
	}
	if node.AsTypePredicateNode().Type == nil {
		if node.AsTypePredicateNode().AssertsModifier != nil {
			return lowering.proveConditionAssertion(node)
		}
		return proof, predicateFailure(lowering, node, "an assertion without a target type is not proved")
	}
	target := lowering.checker.GetTypeAtLocation(node.AsTypePredicateNode().Type)
	field := ""
	if target.Flags()&(checker.TypeFlagsObject|checker.TypeFlagsUnion) != 0 &&
		(&predicateVerifier{l: lowering}).kindTarget(target) {
		field = "kind"
		proof.TaggedView = true
	} else if !predicatePrimitiveTarget(target) {
		return proof, predicateFailure(lowering, node, "the target has an unsupported runtime contract")
	}
	point := lowering.predicateFixedPoint(field)
	if _, ok := point.summaries[node.Parent]; ok {
		return proof, nil
	}
	if failure, ok := point.failures[node.Parent]; ok {
		return predicateProof{}, predicateFailureCopy(failure)
	}
	return predicateProof{}, predicateFailure(lowering, node, "unconverged helper proof")
}

// predicateProofs is one lowering's proof of every type predicate in the program: the declarations with a predicate
// return and a body, in the program's order, and for each verifier mode ("" for the eight typeof cells, "kind" for a
// tag), that mode's fixed point. provePredicate used to walk the program and run a fixed point over all of its
// predicates on every call, 43% of the meter's latent step on tsc's 79 files (#pv935yw). The program and the checker
// are every input to it (the verifier reads the checker, fieldLiteral, symbol, isPanicCall and enumTagHazardOf, never
// typeMapper or other lowering state), so nothing invalidates it. It lives on one lowering, never across lowerings.
type predicateProofs struct {
	declarations []*ast.Node
	modes        map[string]*predicateFixedPoint
	// brandedViews is each branded supertype's view, registered once per source with the error that
	// stopped it, brandedRequests each instance request's verdict by the instance's key, brandedClasses the
	// declared classes assignable to it, classes the classes they're found among, and files the program's
	// files they're declared in (predicates_branded.go).
	brandedViews    map[brandedViewKey]error
	brandedRequests map[string]error
	brandedClasses  map[*checker.Type][]*checker.Type
	classes         []*checker.Type
	files           []*ast.SourceFile
}

// predicateFixedPoint is one mode's verifier run to its end: every declaration's summary, or the error its verify gave
// in the last pass, the pass that proved nothing new. A summary is never dropped and the passes run in the program's
// order, so a summary that provePredicate's early return saw is here too, and a declaration never proved has the
// error from the same final pass it always had.
type predicateFixedPoint struct {
	summaries map[*ast.Node][]predicateTruth
	failures  map[*ast.Node]error
}

// predicateFixedPoint returns mode field's fixed point, running it the first time it's asked.
func (lowering *lowering) predicateFixedPoint(field string) *predicateFixedPoint {
	lowering.proofs()
	if point, ok := lowering.predicateProofs.modes[field]; ok {
		return point
	}
	return lowering.runPredicateFixedPoint(field)
}

// proofs is the lowering's predicateProofs, its declarations found the first time it's asked.
func (lowering *lowering) proofs() *predicateProofs {
	if lowering.predicateProofs == nil {
		proofs := &predicateProofs{
			modes:           map[string]*predicateFixedPoint{},
			brandedViews:    map[brandedViewKey]error{},
			brandedRequests: map[string]error{},
			brandedClasses:  map[*checker.Type][]*checker.Type{},
		}
		var visit ast.Visitor
		visit = func(node *ast.Node) bool {
			if ast.IsFunctionLike(node) &&
				node.Type() != nil &&
				node.Type().Kind == ast.KindTypePredicate &&
				node.Body() != nil {
				proofs.declarations = append(proofs.declarations, node)
			}
			node.ForEachChild(visit)
			return false
		}
		for _, file := range lowering.program.Files() {
			file.AsNode().ForEachChild(visit)
		}
		lowering.predicateProofs = proofs
	}
	return lowering.predicateProofs
}

// runPredicateFixedPoint runs mode field's verifier to its fixed point and keeps it.
func (lowering *lowering) runPredicateFixedPoint(field string) *predicateFixedPoint {
	verifier := &predicateVerifier{l: lowering, field: field, summaries: map[*ast.Node][]predicateTruth{}}
	if field == "" {
		verifier.cells = []string{"string", "number", "boolean", "undefined", "object", "function", "symbol", "bigint"}
	} else {
		// A tag's cells are every kind the program's predicates name, the same set whichever predicate asks.
		verifier.cells = []string{"<other kind>"}
		for _, declaration := range lowering.predicateProofs.declarations {
			verifier.collectKinds(declaration)
		}
	}
	point := &predicateFixedPoint{summaries: verifier.summaries, failures: map[*ast.Node]error{}}
	for {
		changed := false
		for _, declaration := range lowering.predicateProofs.declarations {
			if _, ok := verifier.summaries[declaration]; ok {
				continue
			}
			summary, verifyError := verifier.verify(declaration)
			if verifyError == nil {
				verifier.summaries[declaration] = summary
				delete(point.failures, declaration)
				changed = true
			} else {
				point.failures[declaration] = verifyError
			}
		}
		if !changed {
			break
		}
	}
	lowering.predicateProofs.modes[field] = point
	return point
}

// predicateFailureCopy is a memoized failure for one caller: its own copy of a refusal or a not-yet, so no caller's
// change to it reaches another's.
func predicateFailureCopy(sourceError error) error {
	switch failure := sourceError.(type) {
	case *Refused:
		copied := *failure
		return &copied
	case *NotYet:
		copied := *failure
		return &copied
	}
	return sourceError
}

func predicatePrimitiveTarget(subjectType *checker.Type) bool {
	if subjectType.Flags()&checker.TypeFlagsUnion != 0 {
		for _, memberType := range subjectType.Types() {
			if !predicatePrimitiveTarget(memberType) {
				return false
			}
		}
		return true
	}
	// Literal refinements need value partitions, not just typeof partitions.
	return subjectType.Flags()&(checker.TypeFlagsString|checker.TypeFlagsNumber|checker.TypeFlagsBoolean|checker.TypeFlagsUndefined) != 0 &&
		subjectType.Flags()&(checker.TypeFlagsLiteral|checker.TypeFlagsAny|checker.TypeFlagsUnknown|checker.TypeFlagsTypeParameter) == 0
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
		verifier.l.fieldLiteral(subjectType, "kind") != nil
}

func predicateLiteral(subjectType *checker.Type) (string, bool) {
	if subjectType.Flags()&(checker.TypeFlagsStringLiteral|checker.TypeFlagsNumberLiteral|checker.TypeFlagsBooleanLiteral) == 0 {
		return "", false
	}
	return fmt.Sprintf("%T:%v", subjectType.AsLiteralType().Value(), subjectType.AsLiteralType().Value()), true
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
		if literal := verifier.l.fieldLiteral(subjectType, "kind"); literal != nil {
			verifier.addKind(literal)
		}
	}
	predicate := declaration.Type().AsTypePredicateNode()
	if predicate.Type != nil {
		addTarget(verifier.l.checker.GetTypeAtLocation(predicate.Type))
	}
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindBinaryExpression {
			expression := node.AsBinaryExpression()
			if expression.OperatorToken.Kind == ast.KindEqualsEqualsEqualsToken ||
				expression.OperatorToken.Kind == ast.KindExclamationEqualsEqualsToken {
				verifier.addKind(verifier.l.checker.GetTypeAtLocation(expression.Left))
				verifier.addKind(verifier.l.checker.GetTypeAtLocation(expression.Right))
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
		key, ok := predicateLiteral(verifier.l.fieldLiteral(subjectType, verifier.field))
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
			return verifier.l.checker.GetSymbolAtLocation(parameter.Name())
		}
	}
	return nil
}

func (verifier *predicateVerifier) verify(declaration *ast.Node) ([]predicateTruth, error) {
	parameter := verifier.parameter(declaration)
	if parameter == nil || len(declaration.TypeParameters()) != 0 {
		return nil, predicateFailure(verifier.l, declaration, "a generic or non-parameter target has no body proof")
	}
	for _, parameter := range declaration.Parameters() {
		declared := parameter.AsParameterDeclaration()
		if declared.Initializer != nil || declared.DotDotDotToken != nil || !ast.IsIdentifier(parameter.Name()) {
			return nil, predicateFailure(
				verifier.l,
				parameter,
				"parameter initialization may mutate the tested input before this return path",
			)
		}
	}
	predicate := declaration.Type().AsTypePredicateNode()
	if predicate.Type == nil {
		return nil, predicateFailure(verifier.l, declaration, "an assertion without a target type is not proved")
	}
	target := verifier.l.checker.GetTypeAtLocation(predicate.Type)
	verifier.target, verifier.closedDomain = target, strings.HasSuffix(
		verifier.l.program.FileName(ast.GetSourceFileOfNode(declaration)),
		".a",
	)
	summary := make([]predicateTruth, len(verifier.cells))
	for index, cell := range verifier.cells {
		wanted, ok := verifier.wanted(target, cell)
		if !ok {
			return nil, predicateFailure(verifier.l, declaration, "the target has an unsupported runtime contract")
		}
		path := predicatePath{cell: index, locals: map[*ast.Symbol]predicateTruth{}}
		check := func(node *ast.Node, result predicateTruth) error {
			if predicate.AssertsModifier != nil {
				if !wanted {
					return predicateFailure(verifier.l, node, "normal return does not establish the asserted target")
				}
			} else {
				if result&predicateTrue != 0 && !wanted {
					return predicateFailure(verifier.l, node, "true return does not establish the target")
				}
				if result&predicateFalse != 0 && wanted {
					return predicateFailure(verifier.l, node, "false return does not exclude the target")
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
				return nil, predicateFailure(verifier.l, body, "normal return has no boolean result")
			}
			if checkError := check(body, predicateTrue); checkError != nil {
				return nil, checkError
			}
		}
	}
	return summary, nil
}

func predicateNot(truth predicateTruth) predicateTruth {
	return (truth&predicateTrue)<<1 | (truth&predicateFalse)>>1
}
func predicateCombine(left, right predicateTruth, and bool) predicateTruth {
	var result predicateTruth
	for _, x := range []predicateTruth{predicateTrue, predicateFalse} {
		for _, y := range []predicateTruth{predicateTrue, predicateFalse} {
			if left&x == 0 || right&y == 0 {
				continue
			}
			yes := x == predicateTrue || y == predicateTrue
			if and {
				yes = x == predicateTrue && y == predicateTrue
			}
			if yes {
				result |= predicateTrue
			} else {
				result |= predicateFalse
			}
		}
	}
	return result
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
		if value, ok := path.locals[verifier.l.checker.GetSymbolAtLocation(bare)]; ok {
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
			return 0, predicateFailure(verifier.l, bare, "mutation invalidates the facts before this return path")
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
					// tag is the open enum (rulings.md:142 as amended, #tvw1zkp). .ts keeps the hazard as it was.
					declared := verifier.l.checker.GetTypeOfSymbol(parameter)
					hazard := verifier.l.enumTagHazardOf(declared, verifier.field)
					if verifier.closedDomain {
						hazard = verifier.l.enumTagWalkHazardOf(declared, verifier.field)
					}
					if hazard != enumTagNoHazard {
						reason := predicateTagHazardReason(verifier.field, hazard)
						refused := predicateFailure(verifier.l, bare, reason)
						refused.lyingTag = reason
						return 0, refused
					}
					if verifier.closedDomain {
						if refused := verifier.l.predicateTagDomainRefusal(
							bare,
							declared,
							verifier.target,
							verifier.field,
						); refused != nil {
							return 0, refused
						}
					}
					key, ok := predicateLiteral(verifier.l.checker.GetTypeAtLocation(constant))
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
		symbol := verifier.l.symbol(call.Expression)
		if symbol != nil {
			for _, declaration := range symbol.Declarations {
				if values, ok := verifier.summaries[declaration]; ok {
					// This summary partitions the helper's predicate parameter,
					// not an arbitrary argument with the same caller symbol.
					claim := predicateOfSignature(
						verifier.l.checker,
						verifier.l.checker.GetSignatureFromDeclaration(declaration),
					)
					if claim == nil || claim.ParameterIndex() != 0 {
						return 0, predicateFailure(
							verifier.l,
							bare,
							"helper argument 0 does not occupy its predicate parameter; pass the tested value at the helper's predicate parameter index",
						)
					}
					return values[path.cell], nil
				}
			}
		}
		return 0, predicateFailure(verifier.l, bare, "unconverged or opaque helper on this return path")
	}
	return 0, predicateFailure(verifier.l, bare, "opaque test or possible mutation on this return path")
}

// predicateTagDomainRefusal is rulings.md:142 as amended (Adamic, #s8gy89r, Nov 21; #tvw1zkp): in .a a
// predicate whose body tests the tag proves its target's layout only over a parameter type closed by
// construction. A member of declared whose field can hold any number, a supertype such as Base with
// kind: K, can carry any kind with its own layout, so a tag test over it proves the tag and never the
// layout. It proves the layout only where the closed-kind rule closes that member (closedKinds) and every
// source through which a kind the target carries entered K(member) relates to the target
// (closedKindSourcesFit, cause A's rule): then every value of the member carrying that kind was built at a
// type the target names. A member whose field is a literal is the closed union's case, unchanged.
// Otherwise it's refused at the predicate, naming the member and the two fixes. In .ts the same body stays
// :144's checked predicate.
func (lowering *lowering) predicateTagDomainRefusal(
	node *ast.Node,
	declared, target *checker.Type,
	field string,
) *Refused {
	members := []*checker.Type{declared}
	if declared.Flags()&checker.TypeFlagsUnion != 0 {
		members = declared.Types()
	}
	targets := []*checker.Type{target}
	if target.Flags()&checker.TypeFlagsUnion != 0 {
		targets = target.Types()
	}
	refuse := func(member, tag *checker.Type, why string) *Refused {
		name := lowering.checker.TypeToString(member)
		holds := "is an open numeric enum"
		if !lowering.openNumericEnumType(tag) {
			holds = "can hold any number"
		}
		reason := "the comparison of " +
			field +
			" proves nothing about the layout over " +
			name +
			", whose " +
			field +
			" " +
			holds +
			": " +
			why +
			" (rulings.md:142)"
		return &Refused{
			Where: lowering.program.Where(node),
			What:  "a type predicate whose return is not proven (" + reason + ")",
			Fix: "take a closed union of the members as the parameter in place of " +
				name +
				", or test the layout in the body (adamic/no-type-predicate)",
			lyingTag: reason,
		}
	}
	for _, member := range members {
		if member.Flags()&checker.TypeFlagsPrimitive != 0 {
			continue
		}
		// A tag that can hold any number is asked, not only the whole open enum: two one-member enums hold
		// any number too (tagHoldsAnyNumber, #x2cjvy9's J-pmbsp94), and having no kind domain, are never
		// closed (Lower's question on #tvw1zkp).
		property := lowering.checker.GetPropertyOfType(member, field)
		if property == nil {
			continue
		}
		tag := lowering.checker.GetTypeOfSymbol(property)
		if !lowering.tagHoldsAnyNumber(tag) {
			continue
		}
		kinds, closed, why := lowering.closedKinds(member, field)
		if !closed {
			return refuse(member, tag, why)
		}
		carried := []*checker.Type{kinds}
		if kinds.Flags()&checker.TypeFlagsUnion != 0 {
			carried = kinds.Types()
		}
		for _, kind := range carried {
			if kind.Flags()&checker.TypeFlagsNever != 0 {
				continue
			}
			named := false
			for _, each := range targets {
				if literal := lowering.fieldLiteral(
					each,
					field,
				); literal != nil && checker.Checker_isTypeIdenticalTo(lowering.checker, literal, kind) {
					named = true
					break
				}
			}
			if named && !lowering.closedKindSourcesFit(member, field, kind, target) {
				return refuse(member, tag, "a value of it can carry "+
					lowering.checker.TypeToString(kind)+
					" without "+
					lowering.checker.TypeToString(target)+
					"'s layout")
			}
		}
	}
	return nil
}

func (verifier *predicateVerifier) sameParameter(node *ast.Node, parameter *ast.Symbol) bool {
	bare := ast.SkipParentheses(node)
	return ast.IsIdentifier(bare) && verifier.l.checker.GetSymbolAtLocation(bare) == parameter
}

func (verifier *predicateVerifier) constant(node *ast.Node) bool {
	bare := ast.SkipParentheses(node)
	switch bare.Kind {
	case ast.KindStringLiteral, ast.KindNumericLiteral, ast.KindTrueKeyword, ast.KindFalseKeyword:
		return true
	case ast.KindPropertyAccessExpression:
		symbol := verifier.l.checker.GetSymbolAtLocation(bare)
		return symbol != nil &&
			(symbol.Flags&ast.SymbolFlagsEnumMember != 0 || verifier.l.checker.IsReadonlySymbol(symbol))
	}
	return false
}

func (verifier *predicateVerifier) pure(node *ast.Node) bool {
	bare := ast.SkipParentheses(node)
	return bare.Kind == ast.KindIdentifier || bare.Kind == ast.KindNumericLiteral || bare.Kind == ast.KindStringLiteral
}

func copyPredicatePath(path predicatePath) predicatePath {
	copy := predicatePath{cell: path.cell, locals: map[*ast.Symbol]predicateTruth{}}
	for symbol, value := range path.locals {
		copy.locals[symbol] = value
	}
	return copy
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
				for _, declaration := range statement.AsVariableStatement().DeclarationList.AsVariableDeclarationList().Declarations.Nodes {
					variable := declaration.AsVariableDeclaration()
					if !ast.IsIdentifier(declaration.Name()) || variable.Initializer == nil {
						return nil, predicateFailure(verifier.l, statement, "an unproven alias on this return path")
					}
					value, expressionError := verifier.expression(variable.Initializer, parameter, path)
					if expressionError != nil {
						return nil, expressionError
					}
					path.locals[verifier.l.checker.GetSymbolAtLocation(declaration.Name())] = value
				}
				next = append(next, path)
			case ast.KindExpressionStatement:
				expression := statement.AsExpressionStatement().Expression
				if verifier.neverCall(expression, map[*ast.Node]bool{}) {
					continue
				}
				if verifier.l.isPanicCall(expression) {
					call := expression.AsCallExpression()
					for _, argument := range call.Arguments.Nodes {
						if !verifier.pure(argument) {
							return nil, predicateFailure(
								verifier.l,
								argument,
								"opaque panic argument may mutate this path",
							)
						}
					}
					continue
				}
				if verifier.truthiness && expression.Kind == ast.KindCallExpression {
					return nil, predicateFailure(
						verifier.l,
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
					verifier.l,
					statement,
					"unsupported control flow or mutation on this return path",
				)
			}
		}
		reached = next
	}
	return reached, nil
}

// An assertion on a condition has a truthiness postcondition, not a structural
// target. Partition all possible inputs into truthy and falsy values, rather
// than treating unknown as a boolean or trusting the asserts annotation.
func (lowering *lowering) proveConditionAssertion(node *ast.Node) (predicateProof, error) {
	declaration := node.Parent
	verifier := &predicateVerifier{l: lowering, truthiness: true, cells: []string{"truthy", "falsy"}}
	parameter := verifier.parameter(declaration)
	if parameter == nil || len(declaration.TypeParameters()) != 0 {
		return predicateProof{}, predicateFailure(lowering, node, "a non-parameter assertion has no truthiness proof")
	}
	for _, argument := range declaration.Parameters() {
		declared := argument.AsParameterDeclaration()
		if declared.Initializer != nil || declared.DotDotDotToken != nil || !ast.IsIdentifier(argument.Name()) {
			return predicateProof{}, predicateFailure(
				lowering,
				argument,
				"parameter initialization may change the asserted input",
			)
		}
	}
	if declaration.Body().Kind != ast.KindBlock {
		return predicateProof{}, predicateFailure(lowering, node, "an assertion needs a proved normal return path")
	}
	for cell := range verifier.cells {
		check := func(returned *ast.Node, _ predicateTruth) error {
			if verifier.cells[cell] != "truthy" {
				return predicateFailure(
					lowering,
					returned,
					"normal return does not establish the asserted condition's truthiness",
				)
			}
			return nil
		}
		paths, statementsError := verifier.statements(
			declaration.Body().AsBlock().Statements.Nodes,
			parameter,
			[]predicatePath{{cell: cell, locals: map[*ast.Symbol]predicateTruth{}}},
			check,
		)
		if statementsError != nil {
			return predicateProof{}, statementsError
		}
		if len(paths) != 0 {
			if checkError := check(declaration.Body(), predicateTrue); checkError != nil {
				return predicateProof{}, checkError
			}
		}
	}
	return predicateProof{}, nil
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
	if verifier.l.isPanicCall(bare) {
		return true
	}
	callee := ast.SkipParentheses(bare.AsCallExpression().Expression)
	if !ast.IsIdentifier(callee) && callee.Kind != ast.KindPropertyAccessExpression {
		return false
	}
	symbol := verifier.l.symbol(callee)
	if symbol == nil || len(symbol.Declarations) != 1 {
		return false
	}
	declaration := symbol.Declarations[0]
	if declaration.Kind != ast.KindFunctionDeclaration || declaration.Body() == nil || visiting[declaration] {
		return false
	}
	// The same test a checked predicate's direct call passes: the callee is the declaration itself, by
	// its bare name or as a member of an object that is only a namespace or module, never a value that
	// holds it.
	if !verifier.l.directPredicateCallee(callee, declaration) {
		return false
	}
	signature := verifier.l.checker.GetSignatureFromDeclaration(declaration)
	if signature == nil || verifier.l.checker.GetReturnTypeOfSignature(signature).Flags()&checker.TypeFlagsNever == 0 {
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

// Untreated control flow may escape a block or override a pending throw.
// Ordinary statements before a terminal throw are harmless to non-return,
// even if they mutate state: they are never used as surviving narrowing facts.
func predicateNormalExit(node *ast.Node) bool {
	if ast.IsFunctionLike(node) {
		return false
	}
	switch node.Kind {
	case ast.KindReturnStatement, ast.KindBreakStatement, ast.KindContinueStatement, ast.KindTryStatement:
		return true
	}
	found := false
	node.ForEachChild(func(child *ast.Node) bool {
		if predicateNormalExit(child) {
			found = true
		}
		return found
	})
	return found
}

// Overloads share the implementation's control flow, under their admitted input.
// An annotation is never installed on the implementation as a checker fact.
func (lowering *lowering) predicateOverloadProven(implementation, overload *ast.Node) bool {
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
	claim := predicateOfSignature(lowering.checker, lowering.checker.GetSignatureFromDeclaration(overload))
	if claim == nil || int(claim.ParameterIndex()) >= len(implementation.Parameters()) {
		return false
	}
	index := int(claim.ParameterIndex())
	if index < 0 {
		return false
	}
	parameter := implementation.Parameters()[index]
	if !ast.IsIdentifier(parameter.Name()) ||
		parameter.AsParameterDeclaration().Initializer != nil ||
		parameter.AsParameterDeclaration().DotDotDotToken != nil {
		return false
	}
	admitted, _, rest, censusOverloadParameterError := lowering.censusOverloadParameter(overload.Parameters(), index)
	if censusOverloadParameterError != nil || rest || admitted == nil {
		return false
	}
	changed := false
	var writes ast.Visitor
	writes = func(node *ast.Node) bool {
		if ast.IsIdentifier(node) &&
			lowering.valueSymbol(node) == lowering.symbol(parameter.Name()) &&
			ast.IsAssignmentTarget(node) {
			changed = true
		}
		node.ForEachChild(writes)
		return false
	}
	implementation.Body().ForEachChild(writes)
	if changed {
		return false
	}
	target := claim.Type()
	if target == nil {
		if admitted.Flags()&checker.TypeFlagsBooleanLike == 0 {
			return false
		}
		target = predicateTrueType(lowering.checker)
	}
	proof := predicateFlowProof{
		l:         lowering,
		function:  implementation,
		parameter: parameter,
		declared:  lowering.checker.GetTypeAtLocation(parameter.Name()),
		admitted:  admitted,
		target:    lowering.concrete(target),
		assertion: claim.Kind() == checker.TypePredicateKindAssertsIdentifier,
	}
	return proof.proveBody(overload.Type()) == nil
}

// checkedPredicateDepthCause is checkedPredicateTargetCause's stop for a required field that holds an untagged record.
const checkedPredicateDepthCause = "a checked predicate target whose check would read past the depth bound"

// Reification is limited to independently checkable contracts. Tagged interfaces
// continue through the shared view checker; untagged/callable contracts are not
// silently equated with a primitive typeof test.
func (lowering *lowering) predicateMembership(
	node *ast.Node,
	value ir.Expression,
	source, target *checker.Type,
	local func(string, ir.Type) int,
	depth int,
	allowUntagged bool,
) ([]ir.Statement, ir.Expression, error) {
	concreteTarget := lowering.concrete(target)
	concreteSource := lowering.concrete(source)
	if depth > 8 {
		return nil, nil, lowering.notYet(node, "a recursive predicate overload target")
	}
	equal := func(left, right ir.Expression) ir.Expression {
		return ir.Binary{Operator: ir.Equal, Left: left, Right: right}
	}
	isType := func(name string) ir.Expression {
		return equal(ir.TypeOf{Value: value}, ir.StringConstant{Index: lowering.constant(name)})
	}
	if concreteTarget.Flags()&checker.TypeFlagsUnion != 0 {
		var setup []ir.Statement
		var result ir.Expression = ir.BooleanConstant{Value: false}
		for _, member := range concreteTarget.Types() {
			statements, test, predicateMembershipError := lowering.predicateMembership(
				node,
				value,
				concreteSource,
				member,
				local,
				depth+1,
				allowUntagged,
			)
			if predicateMembershipError != nil {
				return nil, nil, predicateMembershipError
			}
			setup = append(setup, statements...)
			result = ir.Binary{Operator: ir.Or, Left: result, Right: test}
		}
		return setup, result, nil
	}
	if concreteTarget.Flags()&checker.TypeFlagsUndefined != 0 {
		return nil, isType("undefined"), nil
	}
	// null is tested as x === null is (combine, expression.go), against how the value holds it (#m33ax27).
	// A union holds null as its sentinel and undefined as no pointer, so the two never meet. A bare
	// reference holds at most one of them as no pointer, and its source says which, so it's null only
	// where the source holds null and not undefined. A number, a boolean or their maybe pairs never hold
	// null. A bare reference whose source may hold both is held alike, and stops.
	if concreteTarget.Flags()&checker.TypeFlagsNull != 0 {
		switch {
		case value.Type() == ir.Union:
			return nil, ir.IsNull{Value: value}, nil
		case !value.Type().IsReference():
			return nil, ir.BooleanConstant{Value: false}, nil
		case lowering.includesNull(concreteSource) && !lowering.includesUndefined(concreteSource):
			return nil, ir.IsNull{Value: value}, nil
		case !lowering.mayHoldNull(concreteSource):
			return nil, ir.IsNull{Value: value, AlwaysFalse: true}, nil
		}
		return nil, nil, lowering.notYet(node, "a predicate overload null member over "+
			lowering.checker.TypeToString(concreteSource)+
			", whose null and undefined are held alike")
	}
	name := ""
	of := ir.Type(0)
	switch {
	case concreteTarget.Flags()&checker.TypeFlagsStringLike != 0:
		name = "string"
		of = ir.String
	case concreteTarget.Flags()&checker.TypeFlagsNumberLike != 0:
		name = "number"
		of = ir.Number
	case concreteTarget.Flags()&checker.TypeFlagsBooleanLike != 0:
		name = "boolean"
		of = ir.Boolean
	}
	if name != "" {
		test := isType(name)
		if literal, _, ok := lowering.literalConstant(concreteTarget); ok {
			narrowed := value
			if value.Type() == ir.Union {
				narrowed = ir.Narrow{Value: value, To: of}
			} else if value.Type().IsMaybe() {
				narrowed = ir.Unwrap{Value: value}
			}
			if narrowed.Type() != of {
				return nil, nil, lowering.notYet(node, "a predicate overload literal representation")
			}
			test = ir.Binary{Operator: ir.And, Left: test, Right: equal(narrowed, literal)}
		}
		return nil, test, nil
	}
	if parts, isTuple := lowering.nodeArrayTuple(concreteTarget); isTuple {
		return lowering.nodeArrayTupleMembership(node, value, concreteSource, parts, local, depth)
	}
	if lowering.isArrayType(concreteTarget) && (concreteSource.Flags()&checker.TypeFlagsUndefined != 0 ||
		value.Type() == ir.Number ||
		value.Type() == ir.String ||
		value.Type() == ir.Boolean) {
		return nil, ir.BooleanConstant{Value: false}, nil
	}
	if lowering.isArrayType(concreteTarget) && value.Type() == ir.Array {
		arraySource := concreteSource
		if concreteSource.Flags()&checker.TypeFlagsUnion != 0 {
			arraySource = nil
			for _, member := range concreteSource.Types() {
				if lowering.isArrayType(member) {
					if arraySource != nil {
						return nil, nil, lowering.notYet(
							node,
							"a predicate overload over multiple array representations",
						)
					}
					arraySource = member
				}
			}
		}
		if arraySource == nil || !lowering.isArrayType(arraySource) {
			return nil, nil, lowering.notYet(node, "a predicate overload without a known array representation")
		}
		element := lowering.elementTypeOfArray(arraySource)
		// An identical element contract is already admitted on the source array.
		// The overload strengthens only presence, not its element view.
		if checker.Checker_isTypeIdenticalTo(
			lowering.checker,
			lowering.concrete(element),
			lowering.concrete(lowering.elementTypeOfArray(concreteTarget)),
		) {
			return nil, censusCondition(value), nil
		}
		held, known := lowering.kept(element)
		if !known || slotless(held) {
			return nil, nil, lowering.notYet(
				node,
				"a checked predicate overload array element "+lowering.checker.TypeToString(element),
			)
		}
		matches := local("array_matches", ir.Boolean)
		counter := local("array_index", ir.Number)
		read := ir.Read{Local: counter, Of: ir.Number}
		statements, test, predicateMembershipError := lowering.predicateMembership(
			node,
			ir.ArrayIndex{Array: value, Index: read, Element: held},
			element,
			lowering.elementTypeOfArray(concreteTarget),
			local,
			depth+1,
			false,
		)
		if predicateMembershipError != nil {
			return nil, nil, predicateMembershipError
		}
		return predicateArrayScan(
			matches,
			counter,
			censusCondition(value),
			ir.Length{Array: value},
			statements,
			test,
		), ir.Read{Local: matches, Of: ir.Boolean}, nil
	}
	if isClassInstance(concreteTarget) && concreteTarget.Symbol() != nil {
		for _, declaration := range concreteTarget.Symbol().Declarations {
			if declaration.Kind != ast.KindClassDeclaration || len(declaration.TypeParameters()) != 0 {
				continue
			}
			if value.Type() != ir.Object && value.Type() != ir.Union {
				return nil, ir.BooleanConstant{Value: false}, nil
			}
			instance, instantiateError := lowering.instantiate(declaration, concreteTarget, node)
			if instantiateError != nil {
				return nil, nil, instantiateError
			}
			object := value
			if value.Type() == ir.Union {
				object = ir.Narrow{Value: value, To: ir.Object}
			}
			return nil, ir.Binary{
				Operator: ir.And,
				Left:     isType("object"),
				Right:    ir.InstanceOf{Value: object, Class: instance.class},
			}, nil
		}
	}
	// An intersection of plain object types, tsc's Expr & { kind: 9; operator: { kind: 1 } } and
	// EndOfFileToken's Token & JSDocContainer, takes its interface twin's road when its merged kind is one
	// literal: the tag at the call and the view at every read, which checks each field, a nested one's
	// own literal and layout included (#c7w6j0y's compound-node cause, J-cjhxcz6). A part that's a class
	// instance keeps it out, since a class's object is told apart by its identity, not its tag. An
	// intersection takes the branded-supertype road only as a branded base with refined parts (ruling 9).
	intersection := lowering.plainObjectIntersection(concreteTarget) &&
		!slices.ContainsFunc(concreteTarget.Types(), isClassInstance)
	if (concreteTarget.Flags()&checker.TypeFlagsObject != 0 || intersection) &&
		!isClassInstance(concreteTarget) &&
		value.Type() == ir.Object {
		var tags []*checker.Type
		if tag := lowering.fieldLiteral(concreteTarget, "kind"); tag != nil {
			tags = []*checker.Type{tag}
		} else {
			tags = lowering.predicateKindSet(concreteTarget)
		}
		if len(tags) != 0 {
			// The tag chooses the member, and the view checks its layout at every read. A checked
			// predicate's call registers it here, which is what makes an open enum tag safe on the
			// true branch (#k1t2wp9). predicateRefusal registers the same view for a body proven by
			// tag alone, so either covers the other on these programs and no test guards one alone:
			// keep both.
			if _, viewError := lowering.view(node, nil, concreteSource, concreteTarget); viewError != nil {
				return nil, nil, viewError
			}
			// The value enters the view wherever a caller's read is narrowed to it (view_widened.go).
			lowering.viewSources[len(lowering.viewSources)-1].narrows = true
			var matches ir.Expression
			for _, tag := range tags {
				literal, of, known := lowering.literalConstant(tag)
				if !known {
					matches = nil
					break
				}
				test := equal(ir.Property{
					Object:   value,
					Name:     "kind",
					Of:       of,
					View:     "predicate argument.kind",
					ViewType: lowering.checker.TypeToString(tag),
				}, literal)
				if matches == nil {
					matches = test
				} else {
					matches = ir.Binary{Operator: ir.Or, Left: matches, Right: test}
				}
			}
			if matches != nil {
				return nil, ir.Binary{Operator: ir.And, Left: censusCondition(value), Right: matches}, nil
			}
		} else if base, fields := lowering.brandedRefinement(concreteTarget); base != nil {
			// A branded base with refined parts, tsc's NamedDeclaration & { name: DeclarationName }: ruling 9
			// of Nov 24, #c7w6j0y's rule 2 with a branded base, under Language's two conditions
			// (brandedRefinementMembership).
			return lowering.brandedRefinementMembership(
				node,
				value,
				concreteSource,
				concreteTarget,
				base,
				fields,
				local,
				depth,
			)
		} else if !intersection && lowering.brandedSupertype(concreteTarget) {
			// No kind set can say which kinds a branded supertype holds (#c7w6j0y, ruled Oct 31), so the call
			// checks only that the value is an object, and the views check every field where it's read.
			if brandedSupertypeViewsError := lowering.brandedSupertypeViews(
				node,
				concreteSource,
				concreteTarget,
			); brandedSupertypeViewsError != nil {
				return nil, nil, brandedSupertypeViewsError
			}
			return nil, censusCondition(value), nil
		}
	}
	cause := lowering.checkedPredicateTargetCause(concreteTarget)
	if allowUntagged && (cause == "" || cause == checkedPredicateDepthCause) {
		reduced := enumTagReducedType(lowering.checker, concreteTarget)
		object := reduced.Flags()&checker.TypeFlagsObject != 0 ||
			(reduced.Flags()&checker.TypeFlagsIntersection != 0 && intersection)
		if object &&
			!isClassInstance(reduced) &&
			!lowering.isArrayType(reduced) &&
			!checker.IsTupleType(reduced) &&
			lowering.checker.GetPropertyOfType(reduced, "kind") == nil {
			return lowering.untaggedPredicateMembership(
				node,
				value,
				concreteSource,
				reduced,
				local,
				cause == checkedPredicateDepthCause,
			)
		}
	}
	if cause != "" {
		return nil, nil, lowering.notYet(node, cause+" ("+lowering.checker.TypeToString(concreteTarget)+")")
	}
	return nil, nil, lowering.notYet(
		node,
		"checked predicate overload target "+lowering.checker.TypeToString(concreteTarget),
	)
}

// predicateKindSet is the closed kind union that both membership and the false-side domain use.
func (lowering *lowering) predicateKindSet(target *checker.Type) []*checker.Type {
	if target.Flags()&checker.TypeFlagsObject == 0 || isClassInstance(target) {
		return nil
	}
	kind := lowering.checker.GetPropertyOfType(target, "kind")
	if kind == nil || accessorSymbol(kind) {
		return nil
	}
	kindType := lowering.checker.GetTypeOfSymbol(kind)
	// The checker represents a whole numeric enum as a union too, but its domain is open.
	if kindType.Flags()&checker.TypeFlagsUnion == 0 || lowering.tagHoldsAnyNumber(kindType) {
		return nil
	}
	members := kindType.Types()
	for index, member := range members {
		flags := member.Flags()
		const stringEnum = checker.TypeFlagsStringLiteral | checker.TypeFlagsEnumLiteral
		if flags&checker.TypeFlagsNumberLiteral == 0 && flags&stringEnum != stringEnum {
			return nil
		}
		for _, previous := range members[:index] {
			if !tagLiteralsDistinct(previous, member) {
				return nil
			}
		}
	}
	return members
}

// checkedPredicateTargetCause names why an untagged target, one with no kind property, has no check a
// runtime can afford, or "" when a structural check might serve (#c7w6j0y, ruled Oct 30 into group 10,
// with the casts the runtime can't check). Its base, the intersection's named parts, may have no required
// field, as CompilerOptions has only optional fields and an index signature, so nothing identifies the
// value. Or a required field holds an untagged record, alone, in a union or as an array's elements, so
// the check would read structure after structure past the depth bound, as the build infos do. A target
// with a kind property, tagged or a branded supertype, is the tag rules', never this.
func (lowering *lowering) checkedPredicateTargetCause(target *checker.Type) string {
	if target.Flags()&(checker.TypeFlagsObject|checker.TypeFlagsIntersection) == 0 ||
		isClassInstance(target) ||
		lowering.checker.GetPropertyOfType(target, "kind") != nil {
		return ""
	}
	base := []*checker.Type{target}
	if target.Flags()&checker.TypeFlagsIntersection != 0 {
		base = nil
		for _, part := range target.Types() {
			if part.ObjectFlags()&checker.ObjectFlagsAnonymous == 0 {
				base = append(base, part)
			}
		}
		if len(base) == 0 {
			base = target.Types() // Anonymous parts alone are their own base.
		}
	}
	required := false
	for _, part := range base {
		for _, property := range lowering.checker.GetPropertiesOfType(part) {
			required = required || property.Flags&ast.SymbolFlagsOptional == 0
		}
	}
	if !required {
		return "a checked predicate target whose base has no required field to check"
	}
	for _, property := range lowering.checker.GetPropertiesOfType(target) {
		if property.Flags&ast.SymbolFlagsOptional == 0 &&
			lowering.untaggedRecord(lowering.checker.GetTypeOfSymbol(property), map[*checker.Type]bool{}) {
			return checkedPredicateDepthCause
		}
	}
	return ""
}

// untaggedRecord is whether `subjectType` holds an object with no kind property, alone, as a union member or as an
// array's elements: a structure a check could only read field by field. A library type (Map, Date,
// Promise) isn't one, since its check isn't a matter of depth. visited ends a recursive alias, such as
// `type Json = string | number | Json[]`, on its second visit.
// Mutates: visited is the walk's set of types met, shared with every call the walk makes, so each type is walked once.
func (lowering *lowering) untaggedRecord(subjectType *checker.Type, visited map[*checker.Type]bool) bool {
	if visited[subjectType] {
		return false
	}
	visited[subjectType] = true
	if subjectType.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range subjectType.Types() {
			if lowering.untaggedRecord(member, visited) {
				return true
			}
		}
		return false
	}
	if lowering.isArrayType(subjectType) || checker.IsTupleType(subjectType) {
		for _, element := range lowering.checker.GetTypeArguments(subjectType) {
			if lowering.untaggedRecord(element, visited) {
				return true
			}
		}
		return false
	}
	if symbol := subjectType.Symbol(); symbol != nil && len(symbol.Declarations) > 0 {
		if file := ast.GetSourceFileOfNode(symbol.Declarations[0]); load.IsLibrary(file) || load.IsPrelude(file) {
			return false
		}
	}
	return subjectType.Flags()&checker.TypeFlagsObject != 0 &&
		!isClassInstance(subjectType) &&
		lowering.checker.GetPropertyOfType(subjectType, "kind") == nil &&
		len(lowering.checker.GetSignaturesOfType(subjectType, checker.SignatureKindCall)) == 0
}

// A direction is observable whenever the checker still narrows a value read in
// its flow region. This includes aliases of the boolean result and continuation
// flows after return/throw; lexical then/else scanning would miss those reads.
func (lowering *lowering) predicateUseDirections(call *ast.CallExpression) predicateTruth {
	return lowering.predicateUseDirectionsWithReads(call, nil)
}

func (lowering *lowering) predicateUseDirectionsWithReads(
	call *ast.CallExpression,
	observeFalse func(*ast.Node),
) predicateTruth {
	claim := predicateOfSignature(lowering.checker, lowering.checker.GetResolvedSignature(call.AsNode()))
	if claim == nil || int(claim.ParameterIndex()) < 0 || int(claim.ParameterIndex()) >= len(call.Arguments.Nodes) {
		return predicateEither
	}
	argument := ast.SkipParentheses(call.Arguments.Nodes[claim.ParameterIndex()])
	references := []*ast.Node{argument}
	for container := argument; container.Flags&ast.NodeFlagsOptionalChain != 0; {
		switch container.Kind {
		case ast.KindPropertyAccessExpression:
			container = ast.SkipParentheses(container.AsPropertyAccessExpression().Expression)
		case ast.KindElementAccessExpression:
			container = ast.SkipParentheses(container.AsElementAccessExpression().Expression)
		default:
			container = nil
		}
		if container == nil {
			break
		}
		references = append(references, container)
	}
	var directions predicateTruth
	for _, argument := range references {
		directions |= lowering.predicateReferenceDirections(call, argument, observeFalse)
	}
	return directions
}

func (lowering *lowering) predicateReferenceDirections(
	call *ast.CallExpression,
	argument *ast.Node,
	observeFalse func(*ast.Node),
) predicateTruth {
	if argument.Kind != ast.KindIdentifier &&
		argument.Kind != ast.KindPropertyAccessExpression &&
		argument.Kind != ast.KindElementAccessExpression &&
		argument.Kind != ast.KindThisKeyword {
		// Temporary values cannot be narrowed by a later reference read.
		return 0
	}
	declared := lowering.checker.GetTypeAtLocation(argument)
	if argument.Kind == ast.KindIdentifier {
		declared = lowering.checker.GetTypeOfSymbol(lowering.symbol(argument))
	}
	var directions predicateTruth
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if predicateCannotMatch(node, argument) {
			node.ForEachChild(visit)
			return false
		}
		if lowering.predicateNameReads(node, argument) && !predicateWriteOnly(node) && !ast.IsPartOfTypeNode(node) {
			actual := lowering.checker.GetTypeAtLocation(node)
			if !checker.Checker_isTypeIdenticalTo(lowering.checker, actual, declared) {
				if flow := node.FlowNodeData(); flow != nil {
					candidates := lowering.predicateFlowDirections(
						flow.FlowNode,
						call.AsNode(),
						argument,
						map[*ast.FlowNode]bool{},
					)
					for _, direction := range []predicateTruth{predicateTrue, predicateFalse} {
						if candidates&direction == 0 {
							continue
						}
						without := lowering.predicateFlowWithout(flow.FlowNode, call.AsNode(), node, direction)
						unclaimed := predicateFlowType(lowering.checker, node, declared, declared, nil, without)
						if !checker.Checker_isTypeIdenticalTo(lowering.checker, actual, unclaimed) {
							directions |= direction
							if direction == predicateFalse && observeFalse != nil {
								observeFalse(node)
							}
						}
					}
				}
			}
		}
		node.ForEachChild(visit)
		return false
	}
	for _, file := range lowering.program.Files() {
		file.AsNode().ForEachChild(visit)
	}
	return directions
}

// An identifier argument matches only an identifier resolving to its symbol, so one spelled the
// same, or a declaration of it; the checker resolves each other identifier it's asked about, and
// a property name like the b in a.b resolves to nothing, so it then computes spelling suggestions
// it throws away: 94% of tsc's mapToTypeNodes. A declaration of the symbol isn't an identifier, so
// it still reaches the checker.
func predicateCannotMatch(node, argument *ast.Node) bool {
	return argument.Kind == ast.KindIdentifier && node.Kind == ast.KindIdentifier && node.Text() != argument.Text()
}

// predicateNameReads is whether node reads argument's value: a reference in read position that matches
// it, never a declaration's own name, except a shorthand property's name, `{ v }`, which is a declaration
// name and a read of v at once (Compiler's must on #39wtqdj). Its value symbol is the binding it reads, as
// checkedPredicateInferredReference resolves it, and the binder gives it its own flow node, as it gives
// every identifier (measured on #39wtqdj -5).
func (lowering *lowering) predicateNameReads(node, argument *ast.Node) bool {
	if !ast.IsDeclarationName(node) {
		return predicateReadPosition(node) && lowering.predicateSameReference(node, argument)
	}
	parent := node.Parent
	if parent == nil || parent.Kind != ast.KindShorthandPropertyAssignment || argument.Kind != ast.KindIdentifier {
		return false
	}
	value := lowering.checker.GetShorthandAssignmentValueSymbol(parent)
	if value != nil && value.Flags&ast.SymbolFlagsAlias != 0 {
		value = lowering.checker.GetAliasedSymbol(value)
	}
	return value != nil && value == lowering.symbol(argument)
}

// predicateReadPosition is whether node can read a value where it stands: an identifier, this, or an access
// expression, in expression position and never the name after a dot. The checker's isMatchingReference
// also matches nodes that read nothing. Measured on #39wtqdj -5: an assignment to v, `v = x` or `v ??= x`,
// and a VariableDeclaration of v, neither carrying flow data, and the b in a.b when a local is named b,
// which it resolves as a name wherever it stands. Read from isMatchingReference, the same holds for a
// comma, parentheses or a non-null assertion around v and a BindingElement declaring it. A read inside
// one of those is its own node, which the walks visit. IsExpressionNode is what keeps a label out: the
// checker matches the label in `v: for (;;) { break v; }` against a local v, and both carry flow (measured
// on #39wtqdj -6).
func predicateReadPosition(node *ast.Node) bool {
	if node.Kind != ast.KindIdentifier &&
		node.Kind != ast.KindThisKeyword &&
		node.Kind != ast.KindPropertyAccessExpression &&
		node.Kind != ast.KindElementAccessExpression {
		return false
	}
	return ast.IsExpressionNode(node) && !ast.IsRightSideOfPropertyAccess(node)
}

func (lowering *lowering) predicateSameReference(left, right *ast.Node) bool {
	return left != nil && right != nil && predicateMatchingReference(lowering.checker, right, left)
}

// Follow the checker's existing graph rather than inventing branch regions.
// Mutates: seen is the walk's set of flow nodes met, shared with every call the walk makes, so each node is walked
// once.
func (lowering *lowering) predicateFlowDirections(
	flow *ast.FlowNode,
	call, reference *ast.Node,
	seen map[*ast.FlowNode]bool,
) predicateTruth {
	if flow == nil || seen[flow] {
		return 0
	}
	seen[flow] = true
	// A replacement kills earlier predicate facts for this reference. Compound
	// assignments also read the old narrowed value and must keep those checks.
	if flow.Flags&ast.FlowFlagsAssignment != 0 &&
		lowering.predicateSameReference(flow.Node, reference) &&
		predicateWriteOnly(flow.Node) {
		return 0
	}
	var result predicateTruth
	if flow.Flags&ast.FlowFlagsCondition != 0 {
		truth := flow.Flags&ast.FlowFlagsTrueCondition != 0
		result |= lowering.predicateConditionDirection(flow.Node, call, truth, 0)
	}
	if flow.Flags&ast.FlowFlagsSwitchClause != 0 {
		result |= lowering.predicateSwitchDirection(flow.Node.AsFlowSwitchClauseData(), call)
	}
	if flow.Flags&ast.FlowFlagsCall != 0 && flow.Node == call {
		result |= predicateTrue
	}
	result |= lowering.predicateFlowDirections(flow.Antecedent, call, reference, seen)
	for list := flow.Antecedents; list != nil; list = list.Next {
		result |= lowering.predicateFlowDirections(list.Flow, call, reference, seen)
	}
	if flow.Flags&ast.FlowFlagsStart != 0 && flow.Node != nil {
		if outer := flow.Node.FlowNodeData(); outer != nil {
			result |= lowering.predicateFlowDirections(outer.FlowNode, call, reference, seen)
		}
	}
	return result
}

func (lowering *lowering) predicateConditionDirection(node, call *ast.Node, truth bool, depth int) predicateTruth {
	if node == nil || depth > 16 {
		return 0
	}
	bare := ast.SkipParentheses(node)
	if bare == call {
		if truth {
			return predicateTrue
		}
		return predicateFalse
	}
	if bare.Kind == ast.KindPrefixUnaryExpression &&
		bare.AsPrefixUnaryExpression().Operator == ast.KindExclamationToken {
		return lowering.predicateConditionDirection(bare.AsPrefixUnaryExpression().Operand, call, !truth, depth+1)
	}
	if bare.Kind == ast.KindBinaryExpression {
		binary := bare.AsBinaryExpression()
		switch binary.OperatorToken.Kind {
		case ast.KindAmpersandAmpersandToken, ast.KindBarBarToken:
			precise := truth == (binary.OperatorToken.Kind == ast.KindAmpersandAmpersandToken)
			if precise {
				return lowering.predicateConditionDirection(
					binary.Left,
					call,
					truth,
					depth+1,
				) | lowering.predicateConditionDirection(binary.Right, call, truth, depth+1)
			}
			return lowering.predicateConditionDirection(
				binary.Left,
				call,
				true,
				depth+1,
			) | lowering.predicateConditionDirection(
				binary.Left,
				call,
				false,
				depth+1,
			) | lowering.predicateConditionDirection(
				binary.Right,
				call,
				true,
				depth+1,
			) | lowering.predicateConditionDirection(binary.Right, call, false, depth+1)
		case ast.KindEqualsToken, ast.KindBarBarEqualsToken, ast.KindAmpersandAmpersandEqualsToken, ast.KindQuestionQuestionEqualsToken, ast.KindCommaToken:
			return lowering.predicateConditionDirection(binary.Right, call, truth, depth+1)
		case ast.KindEqualsEqualsToken, ast.KindExclamationEqualsToken, ast.KindEqualsEqualsEqualsToken, ast.KindExclamationEqualsEqualsToken:
			// As the checker's narrowTypeByBooleanComparison: compared with a boolean literal, either
			// way round, the other operand narrows as itself or its negation.
			operand, literal := binary.Left, ast.SkipParentheses(binary.Right)
			if !ast.IsBooleanLiteral(literal) {
				operand, literal = binary.Right, ast.SkipParentheses(binary.Left)
			}
			if ast.IsBooleanLiteral(literal) && !ast.IsAccessExpression(ast.SkipParentheses(operand)) {
				equal := binary.OperatorToken.Kind == ast.KindEqualsEqualsToken ||
					binary.OperatorToken.Kind == ast.KindEqualsEqualsEqualsToken
				return lowering.predicateConditionDirection(
					operand,
					call,
					(truth == (literal.Kind == ast.KindTrueKeyword)) == equal,
					depth+1,
				)
			}
		}
	}
	if bare.Kind == ast.KindNonNullExpression || bare.Kind == ast.KindSatisfiesExpression {
		return lowering.predicateConditionDirection(bare.Expression(), call, truth, depth+1)
	}
	if bare.Kind == ast.KindIdentifier {
		if symbol := lowering.symbol(bare); symbol != nil {
			for _, declaration := range symbol.Declarations {
				if declaration.Kind == ast.KindVariableDeclaration && declaration.Parent.Flags&ast.NodeFlagsConst != 0 {
					return lowering.predicateConditionDirection(
						declaration.AsVariableDeclaration().Initializer,
						call,
						truth,
						depth+1,
					)
				}
			}
		}
	}
	return 0
}

// As the checker's narrowTypeBySwitchOnTrue: under switch (true), the case clauses before this
// clause set, and after it when the set holds the default, narrow by their false branch; the set's
// own case clauses by their true branch.
func (lowering *lowering) predicateSwitchDirection(data *ast.FlowSwitchClauseData, call *ast.Node) predicateTruth {
	statement := data.SwitchStatement.AsSwitchStatement()
	if ast.SkipParentheses(statement.Expression).Kind != ast.KindTrueKeyword {
		return 0
	}
	clauses := statement.CaseBlock.AsCaseBlock().Clauses.Nodes
	start, end := int(data.ClauseStart), int(data.ClauseEnd)
	holdsDefault := start == end
	for index := start; index < end; index++ {
		if clauses[index].Kind == ast.KindDefaultClause {
			holdsDefault = true
		}
	}
	var result predicateTruth
	for index, clause := range clauses {
		if clause.Kind != ast.KindCaseClause {
			continue
		}
		switch {
		case index < start || (holdsDefault && index >= end):
			result |= lowering.predicateConditionDirection(clause.Expression(), call, false, 0)
		case index < end && !holdsDefault:
			result |= lowering.predicateConditionDirection(clause.Expression(), call, true, 0)
		}
	}
	return result
}

func predicateWriteOnly(node *ast.Node) bool {
	if node == nil || !ast.IsAssignmentTarget(node) {
		return false
	}
	parent := node.Parent
	for parent != nil && parent.Kind == ast.KindParenthesizedExpression {
		parent = parent.Parent
	}
	return parent != nil &&
		parent.Kind == ast.KindBinaryExpression &&
		parent.AsBinaryExpression().OperatorToken.Kind == ast.KindEqualsToken
}

// Recompute the read with this call's directional fact removed. Merely finding
// an ancestor condition would attribute a later, independent guard's narrowing
// to every earlier call, even after their branches have rejoined.
// Fresh flow nodes keep the pinned checker's cache and original graph untouched.
func (lowering *lowering) predicateFlowWithout(
	root *ast.FlowNode,
	call, reference *ast.Node,
	direction predicateTruth,
) *ast.FlowNode {
	memo := map[*ast.FlowNode]*ast.FlowNode{}
	var clone func(*ast.FlowNode) *ast.FlowNode
	var list func(*ast.FlowList) *ast.FlowList
	list = func(original *ast.FlowList) *ast.FlowList {
		if original == nil {
			return nil
		}
		return &ast.FlowList{Flow: clone(original.Flow), Next: list(original.Next)}
	}
	clone = func(original *ast.FlowNode) *ast.FlowNode {
		if original == nil {
			return nil
		}
		if previous := memo[original]; previous != nil {
			return previous
		}
		copy := &ast.FlowNode{
			Flags: original.Flags &^ (ast.FlowFlagsShared | ast.FlowFlagsReferenced),
			Node:  original.Node,
		}
		memo[original] = copy
		remove := original.Flags&ast.FlowFlagsCall != 0 && original.Node == call && direction == predicateTrue
		if original.Flags&ast.FlowFlagsCondition != 0 {
			truth := original.Flags&ast.FlowFlagsTrueCondition != 0
			remove = lowering.predicateConditionDirection(original.Node, call, truth, 0)&direction != 0
		}
		// Dropping a whole clause set also drops its other clauses' narrowing, which can only widen
		// the unclaimed type and so report the direction, never hide it.
		if original.Flags&ast.FlowFlagsSwitchClause != 0 {
			remove = lowering.predicateSwitchDirection(original.Node.AsFlowSwitchClauseData(), call)&direction != 0
		}
		if remove {
			copy.Flags, copy.Node = ast.FlowFlagsBranchLabel, nil
			copy.Antecedents = &ast.FlowList{Flow: clone(original.Antecedent)}
			return copy
		}
		copy.Antecedent, copy.Antecedents = clone(original.Antecedent), list(original.Antecedents)
		if original.Flags&ast.FlowFlagsStart != 0 &&
			original.Node != nil &&
			original.Node.FlowNodeData() != nil &&
			original.Node.FlowNodeData().FlowNode != nil {
			// Stable identifier captures inherit the container's flow. Reconstruct
			// that edge explicitly, without altering its shared AST flow node.
			if reference.Kind == ast.KindIdentifier ||
				(reference.Kind == ast.KindThisKeyword && ast.IsArrowFunction(original.Node)) {
				copy.Flags, copy.Node = ast.FlowFlagsBranchLabel, nil
				copy.Antecedents = &ast.FlowList{Flow: clone(original.Node.FlowNodeData().FlowNode)}
			}
		}
		if original.Flags&ast.FlowFlagsReduceLabel != 0 {
			data := original.Node.AsFlowReduceLabelData()
			copy.Node = ast.NewFlowReduceLabelData(clone(data.Target), list(data.Antecedents))
		}
		return copy
	}
	return clone(root)
}

func (lowering *lowering) predicateOverloadOrdinal(implementation, overload *ast.Node) int {
	ordinal := 0
	for _, declaration := range lowering.symbol(implementation.Name()).Declarations {
		if declaration.Kind == ast.KindFunctionDeclaration && declaration.Body() == nil {
			ordinal++
			if declaration == overload {
				return ordinal
			}
		}
	}
	return ordinal
}

// Inferred callback predicates are claims too. Independently prove the resolved
// target from their own body; checker inference alone is not admission evidence.
func (lowering *lowering) proveInferredPredicate(function *ast.Node, target *checker.Type) bool {
	claim := predicateOfSignature(lowering.checker, lowering.checker.GetSignatureFromDeclaration(function))
	if claim == nil ||
		claim.Type() == nil ||
		!checker.Checker_isTypeIdenticalTo(lowering.checker, claim.Type(), target) {
		return false
	}
	index := int(claim.ParameterIndex())
	if index < 0 || index >= len(function.Parameters()) {
		return false
	}
	parameter := function.Parameters()[index]
	if parameter.Name().Kind != ast.KindIdentifier ||
		parameter.AsParameterDeclaration().Initializer != nil ||
		parameter.AsParameterDeclaration().DotDotDotToken != nil {
		return false
	}
	changed := false
	var writes ast.Visitor
	writes = func(node *ast.Node) bool {
		if node.Kind == ast.KindIdentifier &&
			lowering.valueSymbol(node) == lowering.symbol(parameter.Name()) &&
			ast.IsAssignmentTarget(node) {
			changed = true
		}
		node.ForEachChild(writes)
		return false
	}
	function.Body().ForEachChild(writes)
	if changed {
		return false
	}
	proof := predicateFlowProof{
		l:         lowering,
		function:  function,
		parameter: parameter,
		declared:  lowering.checker.GetTypeAtLocation(parameter.Name()),
		target:    target,
	}
	return proof.proveBody(function) == nil
}

// predicateArrayScan tests every index up to length, stopping on the first nonmember.
func predicateArrayScan(
	matches, counter int,
	array, length ir.Expression,
	setup []ir.Statement,
	test ir.Expression,
) []ir.Statement {
	index := ir.Read{Local: counter, Of: ir.Number}
	body := append(setup, ir.If{
		Condition: ir.Unary{Operator: ir.Not, Operand: test},
		Then:      []ir.Statement{ir.Assign{Local: matches, Value: ir.BooleanConstant{Value: false}}, ir.Break{}},
	})
	return []ir.Statement{
		ir.Declare{Local: matches, Value: ir.BooleanConstant{Value: false}},
		ir.If{Condition: array, Then: []ir.Statement{
			ir.Assign{Local: matches, Value: ir.BooleanConstant{Value: true}},
			ir.Declare{Local: counter, Value: ir.NumberConstant{Value: 0}},
			ir.Loop{
				Condition: ir.Binary{Operator: ir.Less, Left: index, Right: length},
				Body:      body,
				Update: []ir.Statement{ir.Assign{
					Local: counter,
					Value: ir.Binary{Operator: ir.Add, Left: index, Right: ir.NumberConstant{Value: 1}},
				}},
			},
		}},
	}
}
