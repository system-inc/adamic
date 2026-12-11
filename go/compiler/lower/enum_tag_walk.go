package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

type enumTagWalk struct {
	lowering  *lowering
	reference *ast.Node
	declared  *checker.Type
	seen      map[*ast.FlowNode]bool
	proved    int
	// tests are the local tests an access reference's narrowing steps must sit in, firstProof is where
	// the earliest such step starts, and exempt holds the exact predicate calls among them; all are
	// unused for a name, which no call can change.
	tests      []*ast.Node
	firstProof int
	exempt     map[*ast.Node]bool
}

// proves counts a step that narrows the reference. For an access reference it must sit in one of
// its local tests (node nil, a switch clause's, never does).
func (walk *enumTagWalk) proves(node *ast.Node) bool {
	if walk.tests == nil {
		walk.proved++
		return true
	}
	if !walk.inLocalTests(node) {
		return false
	}
	walk.proved++
	if walk.firstProof < 0 || node.Pos() < walk.firstProof {
		walk.firstProof = node.Pos()
	}
	return true
}

// inLocalTests reports whether node sits in one of an access reference's local tests. A nil node, a
// switch clause's, never does.
func (walk *enumTagWalk) inLocalTests(node *ast.Node) bool {
	if node == nil {
		return false
	}
	for _, testCase := range walk.tests {
		if node.Pos() >= testCase.Pos() && node.End() <= testCase.End() {
			return true
		}
	}
	return false
}

func (walk *enumTagWalk) visit(start *ast.FlowNode) bool {
	flow := start
	for flow != nil {
		if walk.seen[flow] {
			return true
		}
		walk.seen[flow] = true
		switch {
		case flow.Flags&ast.FlowFlagsUnreachable != 0:
			return true
		case flow.Flags&ast.FlowFlagsStart != 0:
			// As the checker does, only a plain name, or this inside an arrow, carries narrowing in
			// from the function around it.
			if flow.Node != nil && (walk.reference.Kind == ast.KindIdentifier ||
				(walk.reference.Kind == ast.KindThisKeyword && ast.IsArrowFunction(flow.Node))) {
				if outer := flow.Node.FlowNodeData(); outer != nil && outer.FlowNode != nil {
					flow = outer.FlowNode
					continue
				}
			}
			return true
		case flow.Flags&ast.FlowFlagsAssignment != 0:
			if predicateMatchingReference(walk.lowering.checker, walk.reference, flow.Node) {
				// An assignment that leaves the declared type, like const node: Node = make(), narrows
				// nothing, and nothing before it reaches the read. One that narrows to what was assigned
				// isn't a recognized step.
				assigned := predicateFlowType(
					walk.lowering.checker,
					walk.reference,
					walk.declared,
					walk.declared,
					nil,
					flow,
				)
				return checker.CheckerIsTypeIdenticalTo(walk.lowering.checker, assigned, walk.declared)
			}
			if enumTagContainsReference(walk.lowering.checker, walk.reference, flow.Node) {
				return true
			}
			flow = flow.Antecedent
		case flow.Flags&ast.FlowFlagsCondition != 0:
			if field := walk.directField(flow.Node); field == "" {
				if call, exact := walk.exactKindCall(flow.Node); exact {
					if !walk.kindPredicateStep(flow, call) {
						return false
					}
					flow = flow.Antecedent
					continue
				}
			}
			if !walk.step(flow, walk.directField(flow.Node)) {
				return false
			}
			flow = flow.Antecedent
		case flow.Flags&ast.FlowFlagsSwitchClause != 0:
			data := flow.Node.AsFlowSwitchClauseData()
			if !walk.stepAt(flow, nil, walk.switchField(data.SwitchStatement)) {
				return false
			}
			flow = flow.Antecedent
		case flow.Flags&(ast.FlowFlagsCall|ast.FlowFlagsArrayMutation) != 0:
			if !walk.step(flow, "") {
				return false
			}
			flow = flow.Antecedent
		case flow.Flags&ast.FlowFlagsReduceLabel != 0:
			// Its target's antecedents are walked whole where the label is reached.
			flow = flow.Antecedent
		case flow.Flags&ast.FlowFlagsLabel != 0:
			for list := flow.Antecedents; list != nil; list = list.Next {
				if !walk.visit(list.Flow) {
					return false
				}
			}
			return true
		default:
			return false
		}
	}
	return true
}

// step judges one narrowing step. A recognized comparison on field passes when that field can't
// lie in the type flowing into it. Any other step passes only when it changes nothing at that
// point but null and undefined, which a pointer test proves; a step judged at its own point, not by
// what later steps would leave, can't be hidden behind a redundant comparison after it.
func (walk *enumTagWalk) step(flow *ast.FlowNode, field string) bool {
	return walk.stepAt(flow, flow.Node, field)
}

// stepAt is step with the node the step's narrowing is written at, which proves places for an
// access reference. A comparison asks enumTagWalkHazardOf, so a closed member's open tag passes: the
// checker keeps that member on both sides of a comparison, so the read is of the checker's own type.
func (walk *enumTagWalk) stepAt(flow *ast.FlowNode, at *ast.Node, field string) bool {
	before := predicateFlowType(
		walk.lowering.checker,
		walk.reference,
		walk.declared,
		walk.declared,
		nil,
		flow.Antecedent,
	)
	if field != "" {
		if walk.lowering.enumTagWalkHazardOf(before, field) != enumTagNoHazard {
			return false
		}
		return walk.proves(at)
	}
	after := predicateFlowType(walk.lowering.checker, walk.reference, walk.declared, walk.declared, nil, flow)
	if checker.CheckerIsTypeIdenticalTo(walk.lowering.checker, after, before) {
		return true
	}
	if handled, passes := walk.nullishOnlyStep(at, before, after); handled {
		return passes
	}
	return false
}

// predicateProves counts an exact predicate's call as a narrowing step. For an access reference the
// call is exempt from codeBetween, but its body's field read runs inside it, so that field's name may
// have no getter anywhere in the program (accessorName).
func (walk *enumTagWalk) predicateProves(at *ast.Node, call kindCall) bool {
	if walk.tests != nil && walk.lowering.accessorName(call.field) {
		return false
	}
	if !walk.proves(at) {
		return false
	}
	if walk.tests != nil {
		walk.exempt[call.call] = true
	}
	return true
}

// kindCall is a direct call to an exact kind predicate whose argument is the reference: the
// comparisons `reference.field === member` its body makes, and whether a `!` turns it around.
type kindCall struct {
	call    *ast.Node
	field   string
	members []*checker.Type
	negated bool
}

// exactKindCall recognizes a condition that calls an exact kind predicate on the reference, under
// parentheses and `!` (#00rd54t, Adamic's ruling, Nov 3, extending Adamic.md#enums.exact-kind-predicate). The predicate
// is exact by its body alone: a function declaration, or a const arrow, that the checker's symbol for
// the callee resolves to (so a shadowing local never qualifies), with one declaration (so not
// overloaded), whose declared return is `p is T` on its first parameter p after any `this`, and
// whose whole body kindPredicateBody recognizes as comparisons on one field and enum. An asserts predicate,
// an inferred one and a const with an annotation don't count. The callee is a bare name, so never a
// method, a namespace member or a value read off an object, and an import or re-export under another
// name resolves to the one declaration. The reference must be the argument at p, as the checker
// matches it. Whether the call proves anything is judged at the call (kindPredicateStep).
func (walk *enumTagWalk) exactKindCall(condition *ast.Node) (kindCall, bool) {
	node := condition
	negated := false
	unwrap := func() {
		node = ast.SkipParentheses(node)
		for node.Kind == ast.KindPrefixUnaryExpression &&
			node.AsPrefixUnaryExpression().Operator == ast.KindExclamationToken {
			negated = !negated
			node = ast.SkipParentheses(node.AsPrefixUnaryExpression().Operand)
		}
	}
	unwrap()
	// `isX(n) === true`, `!== false` and their turns: the call compared with a boolean literal is the
	// call, kept or turned around. `==` and `!=` never reach here (Adamic.md#control.loose-equality-and-with refuses
	// them).
	if node.Kind == ast.KindBinaryExpression {
		binary := node.AsBinaryExpression()
		operator := binary.OperatorToken.Kind
		if operator != ast.KindEqualsEqualsEqualsToken && operator != ast.KindExclamationEqualsEqualsToken {
			return kindCall{}, false
		}
		left, right := ast.SkipParentheses(binary.Left), ast.SkipParentheses(binary.Right)
		if left.Kind == ast.KindTrueKeyword || left.Kind == ast.KindFalseKeyword {
			left, right = right, left
		}
		if right.Kind != ast.KindTrueKeyword && right.Kind != ast.KindFalseKeyword {
			return kindCall{}, false
		}
		if (operator == ast.KindExclamationEqualsEqualsToken) != (right.Kind == ast.KindFalseKeyword) {
			negated = !negated
		}
		node = left
		unwrap()
	}
	if node.Kind != ast.KindCallExpression {
		return kindCall{}, false
	}
	call := node.AsCallExpression()
	callee := ast.SkipParentheses(call.Expression)
	// A bare name only: `ts.isBlock(n)` through a namespace import is a property access and doesn't count.
	if callee.Kind != ast.KindIdentifier || call.QuestionDotToken != nil || node.Flags&ast.NodeFlagsOptionalChain != 0 {
		return kindCall{}, false
	}
	symbol := walk.lowering.symbol(callee)
	if symbol == nil || len(symbol.Declarations()) != 1 {
		return kindCall{}, false
	}
	function := symbol.Declarations()[0]
	if function.Kind == ast.KindVariableDeclaration {
		variable := function.AsVariableDeclaration()
		if function.Parent == nil ||
			function.Parent.Flags&ast.NodeFlagsConst == 0 ||
			variable.Type != nil ||
			variable.Initializer == nil {
			return kindCall{}, false
		}
		function = ast.SkipParentheses(variable.Initializer)
		if function.Kind != ast.KindArrowFunction {
			return kindCall{}, false
		}
	} else if function.Kind != ast.KindFunctionDeclaration {
		return kindCall{}, false
	}
	// The first parameter after a `this` declaration, and the argument at the same place.
	parameters := function.Parameters()
	if len(parameters) > 0 && ast.IsIdentifier(parameters[0].Name()) && parameters[0].Name().Text() == "this" {
		parameters = parameters[1:]
	}
	// A default, an optional mark or a rest would let the body test something other than the
	// argument: isA(undefined) tests the default's kind (Language's attack on 5d222aba).
	if len(parameters) == 0 || !ast.IsIdentifier(parameters[0].Name()) || len(call.Arguments.Nodes) == 0 {
		return kindCall{}, false
	}
	if declaration := parameters[0].AsParameterDeclaration(); declaration.DotDotDotToken != nil ||
		declaration.QuestionToken != nil ||
		declaration.Initializer != nil {
		return kindCall{}, false
	}
	argument := call.Arguments.Nodes[0]
	if argument.Kind == ast.KindSpreadElement ||
		!predicateMatchingReference(walk.lowering.checker, walk.reference, argument) {
		return kindCall{}, false
	}
	parameter := parameters[0].Name()
	annotation := function.Type()
	if annotation == nil || annotation.Kind != ast.KindTypePredicate {
		return kindCall{}, false
	}
	predicate := annotation.AsTypePredicateNode()
	if predicate.AssertsModifier != nil ||
		predicate.Type == nil ||
		predicate.ParameterName.Kind != ast.KindIdentifier ||
		predicate.ParameterName.Text() != parameter.Text() {
		return kindCall{}, false
	}
	body := function.Body()
	if body == nil {
		return kindCall{}, false
	}
	field, members, recognized := walk.lowering.kindPredicateBody(body, parameter)
	if !recognized {
		return kindCall{}, false
	}
	return kindCall{call: node, field: field, members: members, negated: negated}, true
}

// kindPredicateStep judges a kind predicate's call as the finite comparisons its body makes. It
// passes only when that comparison would: the field is read directly off every object member
// flowing in (no accessor), and it can't lie there (enumTagWalkHazardOf, as step asks of a comparison).
// The checker narrows a predicate's call by the predicate's declared type, not by its body, so the
// step also passes only when that narrowing is identical to the comparison's on the side this path
// takes: a predicate whose type disagrees with its own body proves nothing here. A closed member's tag
// is its kind domain K(S) (enumTagClosedTag): the true side keeps it when K(S) meets the compared set;
// the false side drops it only when all of K(S) is in the set. On the true side, a closed S whose
// every source of the compared kind relates to the predicate's type (closedKindSourcesFit) is replaced by
// that type, as the checker narrows it: a value of S carrying the kind was built at a type the predicate
// names (Adamic's ruling on #x2cjvy9 cause A, Nov 19). Otherwise S is kept whole where the predicate's type
// drops it, so the identity check refuses, failing closed. R-T80's check at the call is kept; only the
// refusal of the read moves.
func (walk *enumTagWalk) kindPredicateStep(flow *ast.FlowNode, call kindCall) bool {
	before := enumTagReducedType(
		walk.lowering.checker,
		predicateFlowType(walk.lowering.checker, walk.reference, walk.declared, walk.declared, nil, flow.Antecedent),
	)
	members := []*checker.Type{before}
	if before.Flags()&checker.TypeFlagsUnion != 0 {
		members = before.Types()
	}
	for _, member := range members {
		if member.Flags()&checker.TypeFlagsPrimitive != 0 {
			continue
		}
		property := walk.lowering.checker.GetPropertyOfType(member, call.field)
		if property == nil ||
			property.Flags()&(ast.SymbolFlagsGetAccessor|ast.SymbolFlagsSetAccessor|ast.SymbolFlagsMethod) != 0 {
			return false
		}
	}
	if walk.lowering.enumTagWalkHazardOf(before, call.field) != enumTagNoHazard {
		return false
	}
	taken := flow.Flags&ast.FlowFlagsTrueCondition != 0
	if call.negated {
		taken = !taken
	}
	// The predicate's own type, which the checker narrows the call's true side by.
	var claimed *checker.Type
	if signature := walk.lowering.checker.GetResolvedSignature(call.call); signature != nil {
		if claim := predicateOfSignature(walk.lowering.checker, signature); claim != nil {
			claimed = claim.Type()
		}
	}
	kept := []*checker.Type{}
	for _, member := range members {
		if member.Flags()&checker.TypeFlagsPrimitive != 0 {
			// A comparison of a field reads no primitive, so the true side has none, and the false
			// side keeps it as the checker does.
			if !taken {
				kept = append(kept, member)
			}
			continue
		}
		tag := walk.lowering.checker.GetTypeOfSymbol(walk.lowering.checker.GetPropertyOfType(member, call.field))
		kinds := walk.lowering.enumTagClosedTag(before, member, call.field, tag)
		if kinds != nil {
			tag = kinds
		}
		if taken {
			if walk.lowering.kindSetMeets(tag, call.members) {
				fit := kinds != nil && claimed != nil
				// Every selected kind in K(S) must fit the claim separately. Kinds
				// outside K(S) have no source of S to check; the cache is per kind.
				if fit {
					for _, kind := range call.members {
						if !checker.CheckerIsTypeAssignableTo(walk.lowering.checker, kind, kinds) {
							continue
						}
						if !walk.lowering.closedKindSourcesFit(member, call.field, kind, claimed) {
							fit = false
							break
						}
					}
				}
				if fit {
					kept = append(kept, claimed)
				} else {
					kept = append(kept, member)
				}
			}
		} else if !walk.lowering.kindSetInside(tag, call.members) {
			kept = append(kept, member)
		}
	}
	if len(kept) == 0 {
		return false
	}
	after := enumTagReducedType(
		walk.lowering.checker,
		predicateFlowType(walk.lowering.checker, walk.reference, walk.declared, walk.declared, nil, flow),
	)
	if !checker.CheckerIsTypeIdenticalTo(
		walk.lowering.checker,
		after,
		enumTagReducedType(walk.lowering.checker, walk.lowering.checker.GetUnionType(kept)),
	) {
		return false
	}
	return walk.predicateProves(flow.Node, call)
}

// directField is the field a recognized comparison reads off the reference: `r.f === x`, `!==`,
// `==`, `!=` (either side), `switch (r.f)`, or the truthiness of `r.f`, under parentheses and `!`.
// An optional chain, an element access, and an accessor are not a field read directly.
func (walk *enumTagWalk) directField(condition *ast.Node) string {
	node := ast.SkipParentheses(condition)
	for node.Kind == ast.KindPrefixUnaryExpression &&
		node.AsPrefixUnaryExpression().Operator == ast.KindExclamationToken {
		node = ast.SkipParentheses(node.AsPrefixUnaryExpression().Operand)
	}
	if node.Kind == ast.KindBinaryExpression {
		binary := node.AsBinaryExpression()
		switch binary.OperatorToken.Kind {
		case ast.KindEqualsEqualsEqualsToken, ast.KindExclamationEqualsEqualsToken, ast.KindEqualsEqualsToken,
			ast.KindExclamationEqualsToken:
			if field := walk.fieldRead(binary.Left); field != "" {
				return field
			}
			return walk.fieldRead(binary.Right)
		}
		return ""
	}
	return walk.fieldRead(node)
}

func (walk *enumTagWalk) fieldRead(written *ast.Node) string {
	node := ast.SkipParentheses(written)
	if node.Kind != ast.KindPropertyAccessExpression || node.Flags&ast.NodeFlagsOptionalChain != 0 {
		return ""
	}
	access := node.AsPropertyAccessExpression()
	if access.QuestionDotToken != nil ||
		!predicateMatchingReference(walk.lowering.checker, walk.reference, access.Expression) {
		return ""
	}
	name := access.Name().Text()
	// On a union the property read is the checker's union of each member's own, which doesn't carry
	// an accessor's flags, so each member's own is asked: a getter is a call, never a field read.
	owner := enumTagReducedType(walk.lowering.checker, walk.lowering.checker.GetTypeAtLocation(access.Expression))
	members := []*checker.Type{owner}
	if owner.Flags()&checker.TypeFlagsUnion != 0 {
		members = owner.Types()
	}
	for _, member := range members {
		if member.Flags()&checker.TypeFlagsPrimitive != 0 {
			continue
		}
		property := walk.lowering.checker.GetPropertyOfType(member, name)
		if property == nil ||
			property.Flags()&(ast.SymbolFlagsGetAccessor|ast.SymbolFlagsSetAccessor|ast.SymbolFlagsMethod) != 0 {
			return ""
		}
	}
	return name
}
