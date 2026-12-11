package lower

import (
	"fmt"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// Only independent whole-type body proofs retire checks. A tag-only summary
// does not prove an open interface's other fields.
func (lowering *lowering) checkedPredicateBodyProven(annotation *ast.Node) bool {
	if annotation == nil || annotation.Kind != ast.KindTypePredicate {
		return false
	}
	if lowering.proveFlowPredicate(annotation) == nil {
		return true
	}
	proof, provePredicateError := lowering.provePredicate(annotation)
	return provePredicateError == nil && !proof.TaggedView
}

// Callback producers may retain the shared field views required by a tag proof.
func (lowering *lowering) checkedPredicateArgumentProven(annotation *ast.Node) bool {
	if lowering.proveFlowPredicate(annotation) == nil {
		return true
	}
	if _, provePredicateError := lowering.provePredicate(annotation); provePredicateError != nil {
		return false
	}
	return lowering.predicateRefusal(annotation) == nil
}

func (lowering *lowering) checkedPredicateDirections(
	call *ast.CallExpression,
	claim *checker.TypePredicate,
) predicateTruth {
	if claim.Kind() == checker.TypePredicateKindAssertsIdentifier {
		return predicateTrue
	}
	directions := predicateTrue
	index := int(claim.ParameterIndex())
	if index < 0 || index >= len(call.Arguments.Nodes) {
		return directions
	}
	argument := ast.SkipParentheses(call.Arguments.Nodes[index])
	if argument.Kind != ast.KindIdentifier &&
		argument.Kind != ast.KindPropertyAccessExpression &&
		argument.Kind != ast.KindElementAccessExpression &&
		argument.Kind != ast.KindThisKeyword {
		return directions
	}
	source := lowering.checker.GetTypeAtLocation(argument)
	narrowed := lowering.checkedPredicateFalseType(call, argument, source)
	if checker.CheckerIsTypeIdenticalTo(lowering.checker, source, narrowed) {
		return directions
	}
	// The false side is checked only where a read observes it (#39wtqdj, Adamic's ruling of Nov 11, which
	// reads Adamic.md#narrowing.checked-predicate as :146 reads a bodyless overload). Read-based flow discovery covers
	// boolean aliases, captures, and continuation paths after an early return, and keeps a read where the two sides
	// merge that the false side still narrows; predicateFalseRead adds every read the false side reaches
	// before they merge, by the flow graph alone. A false side nothing reads makes no claim the program can
	// see: its check is dropped, and recordPredicateSite counts the direction unobservable.
	if lowering.predicateUseDirections(call)&predicateFalse != 0 || lowering.predicateFalseRead(call, argument) {
		return predicateEither
	}
	return directions
}

// Ask the pinned checker whether this call's false condition excludes a part
// of the incoming type. The annotation supplies a claim, never body evidence.
func (lowering *lowering) checkedPredicateFalseType(
	call *ast.CallExpression,
	argument *ast.Node,
	source *checker.Type,
) *checker.Type {
	flow := &ast.FlowNode{
		Flags:      ast.FlowFlagsFalseCondition,
		Node:       call.AsNode(),
		Antecedent: &ast.FlowNode{Flags: ast.FlowFlagsStart},
	}
	return predicateFlowType(lowering.checker, argument, source, source, nil, flow)
}

// checkedPredicateClosedRemainder is the type the checker narrows a direct call's argument to when the
// predicate answers false, when every member of the argument's incoming type, so of the remainder and of
// what the false side excludes, can be told by its tag at run time: an object whose
// `kind` is a declared field (a property signature or a field, never an accessor, so the test and a later
// read can't disagree) holding one literal, distinct by value from every other member's (tagLiteralsDistinct,
// so two SyntaxKind members that alias one value are never told apart). nil otherwise: an open remainder,
// a member with no literal kind, a class instance, a shared value, or an argument that isn't a reference.
//
// tsc's open `isX(node: Node)` makes the false side over Node's open SyntaxKind uncheckable, but a call on
// an argument held as a closed union of tagged nodes narrows its false side to the rest of that union. The
// false side's soundness is the check that follows, never the argument's type: the value's own tag must be
// in the remainder's set, read through checked views as the true side's is, so a predicate that answers
// false wrongly, or a value whose tag is outside its declared union however it got there, stops loudly
// (#w3e1vr8, Lower's, Language's and Adamic's reading, applying Adamic.md#classes.narrow-overload-result and
// Adamic.md#narrowing.checked-predicate).
func (lowering *lowering) checkedPredicateClosedRemainder(call *ast.CallExpression, index int) *checker.Type {
	if index < 0 || index >= len(call.Arguments.Nodes) {
		return nil
	}
	argument := ast.SkipParentheses(call.Arguments.Nodes[index])
	if argument.Kind != ast.KindIdentifier &&
		argument.Kind != ast.KindPropertyAccessExpression &&
		argument.Kind != ast.KindElementAccessExpression &&
		argument.Kind != ast.KindThisKeyword {
		return nil
	}
	incoming := lowering.checker.GetTypeAtLocation(argument)
	remainder := lowering.concrete(lowering.checkedPredicateFalseType(call, argument, incoming))
	// Every member of the argument's incoming type is judged, not just the remainder's: a remainder tag
	// that a member the false side excludes also holds would pass the check for the excluded member.
	incoming = lowering.concrete(incoming)
	members := []*checker.Type{incoming}
	if incoming.Flags()&checker.TypeFlagsUnion != 0 {
		members = incoming.Types()
	}
	var tags []*checker.Type
	for _, member := range members {
		// 12 A's `never` road stays over plain members, so an intersection member keeps main's refusal.
		if remainder.Flags()&checker.TypeFlagsNever != 0 && member.Flags()&checker.TypeFlagsIntersection != 0 {
			return nil
		}
		if !lowering.checkedPredicateRemainderField(member) {
			return nil
		}
		tag := lowering.fieldLiteral(member, "kind")
		if tag == nil || lowering.tagHoldsAnyNumber(tag) {
			return nil
		}
		for _, other := range tags {
			if !tagLiteralsDistinct(tag, other) {
				return nil
			}
		}
		tags = append(tags, tag)
	}
	if len(tags) == 0 {
		return nil
	}
	return remainder
}

// checkedPredicateRemainderField checks the declarations that give a member its kind.
func (lowering *lowering) checkedPredicateRemainderField(member *checker.Type) bool {
	parts := []*checker.Type{member}
	if member.Flags()&checker.TypeFlagsIntersection != 0 {
		// Ruling 12 B: check each plain object's own declaration, since the merged
		// property is synthetic and may hide an accessor. Read the literal from the
		// merged type in checkedPredicateClosedRemainder.
		if !lowering.plainObjectIntersection(member) {
			return false
		}
		parts = member.Types()
	}
	hasField := false
	for _, part := range parts {
		if part.Flags()&checker.TypeFlagsObject == 0 || isClassInstance(part) {
			return false
		}
		property := lowering.checker.GetPropertyOfType(part, "kind")
		if property == nil {
			continue
		}
		if len(property.Declarations()) == 0 {
			return false
		}
		for _, declaration := range property.Declarations() {
			if declaration.Kind != ast.KindPropertySignature && declaration.Kind != ast.KindPropertyDeclaration {
				return false
			}
		}
		hasField = true
	}
	return hasField
}

// predicateFalseRead is whether a read of argument, the reference call narrows, sits where the checker's
// flow graph carries call's false answer to it, decided by the graph and never by comparing types
// (Language's condition on #39wtqdj): walking the read's flow chain back, some path meets a condition that
// narrows by the false answer before any assignment replacing the reference, whatever other narrowings
// stand between, and no path meets one that narrows by the true answer alone. A read both sides reach
// stands after they merge, where predicateUseDirections' test, the read's type with and without the false
// side, decides. That covers a false branch, an else, the code after an early exit on the true side, a
// conditional's or an && or || operand, a const alias, a switch (true) clause, a closure made on the false
// path, and a later call of the same predicate on the same reference. A finally's reduced label, which the
// checker reads with fewer antecedents than the graph holds, can make a path look merged that isn't, so
// behind one a false meeting counts alone. Flow graphs never cross files, so the call's own file holds
// every read.
func (lowering *lowering) predicateFalseRead(call *ast.CallExpression, argument *ast.Node) bool {
	return lowering.predicateFalseReadMatching(call, argument, func(*ast.Node) bool { return true })
}

func (lowering *lowering) predicateFalseReadMatching(
	call *ast.CallExpression,
	argument *ast.Node,
	matches func(*ast.Node) bool,
) bool {
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if !predicateCannotMatch(node, argument) &&
			lowering.predicateNameReads(node, argument) &&
			!predicateWriteOnly(node) &&
			!ast.IsPartOfTypeNode(node) {
			// A read without flow data can't be shown unreached by the false answer.
			flow := node.FlowNodeData()
			if (flow == nil || lowering.predicateFalseReaches(flow.FlowNode, call.AsNode(), argument)) &&
				matches(node) {
				return true
			}
		}
		return node.ForEachChild(visit)
	}
	return ast.GetSourceFileOfNode(call.AsNode()).AsNode().ForEachChild(visit)
}

// predicateFalseReaches is predicateFalseRead's test for one read, from its flow node: whether the paths
// back from it meet call's false answer and none meets its true answer alone, each path ending at the
// first condition of call it meets or at a write-only assignment to reference, as predicateFlowDirections
// ends it.
func (lowering *lowering) predicateFalseReaches(flow *ast.FlowNode, call, reference *ast.Node) bool {
	falseMet, trueMet, reduced := false, false, false
	seen := map[*ast.FlowNode]bool{}
	var walk func(*ast.FlowNode)
	walk = func(flow *ast.FlowNode) {
		if flow == nil || seen[flow] {
			return
		}
		seen[flow] = true
		if flow.Flags&ast.FlowFlagsAssignment != 0 &&
			lowering.predicateSameReference(flow.Node, reference) &&
			predicateWriteOnly(flow.Node) {
			return
		}
		var met predicateTruth
		if flow.Flags&ast.FlowFlagsCondition != 0 {
			met = lowering.predicateConditionDirection(flow.Node, call, flow.Flags&ast.FlowFlagsTrueCondition != 0, 0)
		}
		if flow.Flags&ast.FlowFlagsSwitchClause != 0 {
			met = lowering.predicateSwitchDirection(flow.Node.AsFlowSwitchClauseData(), call)
		}
		if met != 0 {
			// A condition the walk reads both ways at once, as an || compared with true, carries the false
			// answer on this path, so it counts as false, never as a merge.
			falseMet = falseMet || met&predicateFalse != 0
			trueMet = trueMet || met == predicateTrue
			return
		}
		reduced = reduced || flow.Flags&ast.FlowFlagsReduceLabel != 0
		walk(flow.Antecedent)
		for list := flow.Antecedents; list != nil; list = list.Next {
			walk(list.Flow)
		}
		if flow.Flags&ast.FlowFlagsStart != 0 && flow.Node != nil {
			if outer := flow.Node.FlowNodeData(); outer != nil {
				walk(outer.FlowNode)
			}
		}
	}
	walk(flow)
	return falseMet && (!trueMet || reduced)
}

// checkedPredicateUnclassifiedUse names where the call's result goes when the direction walk
// can't say what the checker narrows there, "" when it can. Climbing through what the checker's
// narrowType reads through (parentheses, !, && and ||, a comparison with a boolean literal, an
// assignment's or a comma's right side), it stops at the first other parent. A condition the walk
// reads, a const alias, a discarded value, a call's argument, or a conditional's branch is read. Any other parent is a
// value the walk reads no direction from, so it must not stand in a condition or an alias, and must be one
// the checker narrows nothing by; anything else is named, so an unread narrowing stops as NotYet
// instead of going unchecked.
func (lowering *lowering) checkedPredicateUnclassifiedUse(call *ast.CallExpression) string {
	node, parent := call.AsNode(), call.AsNode().Parent
	for ; parent != nil && checkedPredicateTransparent(parent, node); node, parent = parent, parent.Parent {
	}
	// A function whose returns the checker infers a predicate from narrows its callers by this
	// result, and a call of an inferred predicate is never checked.
	// A checked closure checks its own claim at each return, whether the claim is its annotation or its
	// producer's written one (road (B) on #fx9waqy), so it's read as an annotated function is.
	if function := ast.GetContainingFunction(
		call.AsNode(),
	); function != nil && function.Type() == nil && !lowering.checkedPredicateClosure(function) {
		if signature := lowering.checker.GetSignatureFromDeclaration(function); signature != nil {
			if claim := predicateOfSignature(lowering.checker, signature); claim != nil {
				if use := lowering.checkedPredicateInferredUse(
					call.AsNode(),
					function,
					claim,
					parent != nil && checkedPredicateAlias(parent, node),
				); use != "" {
					return "returned from a function the checker infers a type predicate for, " + use
				}
			}
		}
	}
	if parent != nil && parent.Kind == ast.KindArrowFunction && lowering.checkedInferredArrowSlot(parent) != nil {
		return ""
	}
	if parent == nil ||
		checkedPredicateCondition(parent, node) ||
		checkedPredicateAlias(parent, node) ||
		parent.Kind == ast.KindExpressionStatement ||
		parent.Kind == ast.KindVoidExpression {
		return ""
	}
	// The checker narrows nothing through a call's argument (#6fas8b6, Lower's ruling of Oct 29). An
	// assertion of that parameter narrows the true side only, which this call already checks.
	if (parent.Kind == ast.KindCallExpression || parent.Kind == ast.KindNewExpression) && parent.Expression() != node {
		return ""
	}
	// The checker narrows nothing by a conditional's value, its test having returned above: its narrowType
	// and the binder's isNarrowingExpression read no ConditionalExpression, and the binder binds each branch
	// with no flow condition of its own, so nothing past the conditional narrows by this call, wherever the
	// conditional stands. A narrowing by the call inside its branch, as under an && there, is a flow
	// condition, which the direction walk reads (#tpym95j: tsc's nodeCanBeDecorated and
	// isValidESSymbolDeclaration, each a branch's call in a conditional that is an && or || operand).
	if parent.Kind == ast.KindConditionalExpression {
		return ""
	}
	for child, holder := parent, parent.Parent; holder != nil &&
		!ast.IsFunctionLike(holder); child, holder = holder, holder.Parent {
		if checkedPredicateCondition(holder, child) || checkedPredicateAlias(holder, child) {
			return "read by " + describe(parent) + " inside a condition"
		}
	}
	switch parent.Kind {
	case ast.KindBinaryExpression, ast.KindPrefixUnaryExpression, ast.KindConditionalExpression,
		ast.KindSwitchStatement, ast.KindCaseClause, ast.KindVariableDeclaration, ast.KindTypeOfExpression,
		ast.KindAwaitExpression, ast.KindAsExpression, ast.KindCallExpression, ast.KindNewExpression,
		ast.KindTemplateSpan, ast.KindArrayLiteralExpression, ast.KindPropertyAssignment, ast.KindSpreadElement,
		ast.KindReturnStatement, ast.KindArrowFunction, ast.KindThrowStatement, ast.KindPropertyDeclaration,
		ast.KindParameter, ast.KindElementAccessExpression, ast.KindForStatement:
		return ""
	}
	return "read by " + describe(parent)
}

// checkedPredicateInferredUse names what leaves a checked call in function, whose predicate the
// checker infers, standing on an answer nobody checks, "" when nothing does (#6fas8b6, Lower's ruling
// of Oct 29). The checker infers the predicate from the one returned expression, so a call elsewhere
// in the body is any other call, unless it initializes a const the returned expression can narrow
// through. Inside it, the returned expression must be calls claiming a predicate on the claimed
// parameter, joined by && and || alone: then the function's true implies a true from one of them,
// which stands as it does at any call of it, checked, proven or trusted. Its false rests on their
// false answers, which nothing here checks, so no use of the function may read it: a direct call has
// to be one whose false direction the walk finds unobservable, and the function passed as a value has
// to go to a parameter whose type carries no predicate. Any other use, and a function whose uses can't
// all be found, is named.
func (lowering *lowering) checkedPredicateInferredUse(
	call, function *ast.Node,
	claim *checker.TypePredicate,
	aliased bool,
) string {
	name := describe(function)
	if function.Kind == ast.KindFunctionDeclaration && function.Name() != nil {
		name = function.Name().Text()
	}
	returned := checkedPredicateReturned(function)
	if returned == nil {
		return name + ", with no one returned expression the walk finds"
	}
	inside := false
	for node := call; node != nil && node != function; node = node.Parent {
		inside = inside || node == returned
	}
	if !inside {
		if aliased {
			return name + ", through a const its returned expression can narrow by"
		}
		return ""
	}
	index := int(claim.ParameterIndex())
	if claim.Kind() != checker.TypePredicateKindIdentifier || index < 0 || index >= len(function.Parameters()) {
		return name + ", claiming what isn't a parameter"
	}
	if part := lowering.checkedPredicateInferredPart(
		returned,
		lowering.symbol(function.Parameters()[index].Name()),
	); part != nil {
		return name + ", whose returned expression holds " + describe(part) + " at " + lowering.program.Where(part)
	}
	// Every use of a function declaration spells its name, but an export's: a namespace object can
	// reach it by a computed key.
	if function.Kind != ast.KindFunctionDeclaration || function.Name() == nil {
		return name + ", whose uses the walk doesn't follow"
	}
	if ast.HasSyntacticModifier(function, ast.ModifierFlagsExport) {
		return name + ", exported"
	}
	symbol := lowering.symbol(function.Name())
	use := ""
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindIdentifier &&
			node.Text() == name &&
			node != function.Name() &&
			!ast.IsPartOfTypeNode(node) {
			use = lowering.checkedPredicateInferredReference(node, symbol)
		}
		if use == "" {
			node.ForEachChild(visit)
		}
		return use != ""
	}
	for _, file := range lowering.program.Files() {
		if file.AsNode().ForEachChild(visit) {
			return name + ", " + use
		}
	}
	return ""
}

// checkedPredicateReturned is the one expression the checker infers function's predicate from, as
// its getTypePredicateFromBody finds it: an arrow's expression body, or the body's one return.
func checkedPredicateReturned(function *ast.Node) *ast.Node {
	body := function.Body()
	if body == nil {
		return nil
	}
	if body.Kind != ast.KindBlock {
		return body
	}
	var returned *ast.Node
	if ast.ForEachReturnStatement(body, func(statement *ast.Node) bool {
		if returned != nil || statement.Expression() == nil {
			return true
		}
		returned = statement.Expression()
		return false
	}) {
		return nil
	}
	return returned
}

// checkedPredicateInferredPart is the first part of a returned expression that isn't a call claiming
// a predicate on parameter, read through parentheses, && and ||, or nil when there is none.
func (lowering *lowering) checkedPredicateInferredPart(node *ast.Node, parameter *ast.Symbol) *ast.Node {
	switch node.Kind {
	case ast.KindParenthesizedExpression:
		return lowering.checkedPredicateInferredPart(node.Expression(), parameter)
	case ast.KindBinaryExpression:
		binary := node.AsBinaryExpression()
		if binary.OperatorToken.Kind == ast.KindAmpersandAmpersandToken ||
			binary.OperatorToken.Kind == ast.KindBarBarToken {
			if part := lowering.checkedPredicateInferredPart(binary.Left, parameter); part != nil {
				return part
			}
			return lowering.checkedPredicateInferredPart(binary.Right, parameter)
		}
	case ast.KindCallExpression:
		signature := lowering.checker.GetResolvedSignature(node)
		if node.Flags&ast.NodeFlagsOptionalChain != 0 || signature == nil {
			return node
		}
		claim := predicateOfSignature(lowering.checker, signature)
		if claim == nil || claim.Kind() != checker.TypePredicateKindIdentifier || claim.Type() == nil {
			return node
		}
		index := int(claim.ParameterIndex())
		if index >= 0 &&
			index < len(node.Arguments()) &&
			parameter != nil &&
			lowering.symbol(ast.SkipParentheses(node.Arguments()[index])) == parameter {
			return nil
		}
	}
	return node
}

// checkedPredicateInferredReference names how identifier uses an inferred predicate, the function
// declaration symbol names, when the use can read the function's false side, "" when it can't or
// identifier names something else.
func (lowering *lowering) checkedPredicateInferredReference(identifier *ast.Node, symbol *ast.Symbol) string {
	referenced := lowering.symbol(identifier)
	if identifier.Parent.Kind == ast.KindShorthandPropertyAssignment {
		// A shorthand field's name is the field; the value it stores is the function.
		referenced = lowering.checker.GetShorthandAssignmentValueSymbol(identifier.Parent)
		if referenced != nil && referenced.Flags()&ast.SymbolFlagsAlias != 0 {
			referenced = lowering.checker.GetAliasedSymbol(referenced)
		}
		if referenced == symbol {
			return "used at " + lowering.program.Where(identifier) + " by " + describe(identifier.Parent)
		}
	}
	if referenced != symbol {
		return ""
	}
	reference := identifier
	for reference.Parent.Kind == ast.KindParenthesizedExpression {
		reference = reference.Parent
	}
	holder := reference.Parent
	switch {
	case holder.Kind == ast.KindTypeQuery:
		// A typeof in a type names the function's type; the value goes wherever it's passed.
		return ""
	case holder.Kind == ast.KindCallExpression && holder.Expression() == reference:
		signature := lowering.checker.GetResolvedSignature(holder)
		if signature == nil {
			return "called at " + lowering.program.Where(holder) + " with no signature"
		}
		if claim := predicateOfSignature(
			lowering.checker,
			signature,
		); claim != nil && lowering.checkedPredicateDirections(holder.AsCallExpression(), claim)&predicateFalse != 0 {
			return "whose false side the call at " + lowering.program.Where(holder) + " reads"
		}
		return ""
	case holder.Kind == ast.KindCallExpression || holder.Kind == ast.KindNewExpression:
		// The value narrows only where a call through it does: through a parameter typed with a predicate.
		if parameter := lowering.slotType(reference); parameter != nil && lowering.predicateValued(parameter) {
			return "passed at " + lowering.program.Where(reference) + " to a parameter typed with a type predicate"
		}
		return ""
	}
	return "used at " + lowering.program.Where(identifier) + " by " + describe(holder)
}

// checkedPredicateTransparent is whether the checker's narrowType reads through parent to child.
func checkedPredicateTransparent(parent, child *ast.Node) bool {
	switch parent.Kind {
	case ast.KindParenthesizedExpression, ast.KindNonNullExpression, ast.KindSatisfiesExpression:
		return true
	case ast.KindPrefixUnaryExpression:
		return parent.AsPrefixUnaryExpression().Operator == ast.KindExclamationToken
	case ast.KindBinaryExpression:
		binary := parent.AsBinaryExpression()
		switch binary.OperatorToken.Kind {
		case ast.KindAmpersandAmpersandToken, ast.KindBarBarToken:
			return true
		case ast.KindEqualsToken, ast.KindBarBarEqualsToken, ast.KindAmpersandAmpersandEqualsToken,
			ast.KindQuestionQuestionEqualsToken, ast.KindCommaToken:
			return child == binary.Right
		case ast.KindEqualsEqualsToken, ast.KindExclamationEqualsToken, ast.KindEqualsEqualsEqualsToken,
			ast.KindExclamationEqualsEqualsToken:
			other := binary.Left
			if child == binary.Left {
				other = binary.Right
			}
			return ast.IsBooleanLiteral(ast.SkipParentheses(other)) &&
				!ast.IsAccessExpression(ast.SkipParentheses(child))
		}
	}
	return false
}

// checkedPredicateCondition is whether child is a condition the binder gives flow conditions to:
// a statement's or a conditional's test, an operand of && or ||, or a switch (true) case.
func checkedPredicateCondition(holder, child *ast.Node) bool {
	switch holder.Kind {
	case ast.KindIfStatement:
		return holder.AsIfStatement().Expression == child
	case ast.KindWhileStatement:
		return holder.AsWhileStatement().Expression == child
	case ast.KindDoStatement:
		return holder.AsDoStatement().Expression == child
	case ast.KindForStatement:
		return holder.AsForStatement().Condition == child
	case ast.KindConditionalExpression:
		return holder.AsConditionalExpression().Condition == child
	case ast.KindBinaryExpression:
		operator := holder.AsBinaryExpression().OperatorToken.Kind
		return operator == ast.KindAmpersandAmpersandToken || operator == ast.KindBarBarToken
	case ast.KindCaseClause:
		statement := holder.Parent.Parent
		return holder.Expression() == child &&
			statement.Kind == ast.KindSwitchStatement &&
			ast.SkipParentheses(statement.AsSwitchStatement().Expression).Kind == ast.KindTrueKeyword
	}
	return false
}

// checkedPredicateAlias is whether child initializes a const, which the checker narrows through
// wherever the const stands in a condition.
func checkedPredicateAlias(holder, child *ast.Node) bool {
	return holder.Kind == ast.KindVariableDeclaration &&
		holder.AsVariableDeclaration().Initializer == child &&
		holder.Parent.Flags&ast.NodeFlagsConst != 0
}

// A tag is a full membership test only when the admitted source has a
// complete discriminant partition. Open structural domains need a negative
// view-membership operation, which this train does not provide.
func (lowering *lowering) checkedPredicateTagDomain(source, target *checker.Type) bool {
	return lowering.checkedPredicateTagDomainSeen(source, target, false, map[[2]*checker.Type]bool{})
}

// The true check proves the layout only when no source member outside the
// target can hold the wanted tag (#drwm5pj): two members of one enum sharing a
// value are one type to the checker, and a field an open numeric enum types,
// like tsc's kind: SyntaxKind, can hold any of its values. Untagged members and
// a plain kind: number stay the existing reification's gap.
func (lowering *lowering) checkedPredicateTagProvesLayout(source, target *checker.Type) bool {
	return lowering.checkedPredicateTagDomainSeen(source, target, true, map[[2]*checker.Type]bool{})
}

// checkedPredicateTagDomainSeen is checkedPredicateTagProvesLayout past the pairs already being judged on this path.
//
// Mutates: seen is the path's pairs in progress, each added while it's judged and taken out after.
func (lowering *lowering) checkedPredicateTagDomainSeen(
	source, target *checker.Type,
	positive bool,
	seen map[[2]*checker.Type]bool,
) bool {
	concreteSource, concreteTarget := lowering.concrete(source), lowering.concrete(target)
	key := [2]*checker.Type{concreteSource, concreteTarget}
	if seen[key] {
		return false
	}
	seen[key] = true
	defer delete(seen, key)
	if lowering.isArrayType(concreteTarget) {
		members := []*checker.Type{concreteSource}
		if concreteSource.Flags()&checker.TypeFlagsUnion != 0 {
			members = concreteSource.Types()
		}
		for _, member := range members {
			if !lowering.isArrayType(member) {
				continue
			}
			from, to := lowering.elementTypeOfArray(member), lowering.elementTypeOfArray(concreteTarget)
			if !checker.CheckerIsTypeIdenticalTo(lowering.checker, from, to) &&
				!lowering.checkedPredicateTagDomainSeen(from, to, positive, seen) {
				return false
			}
		}
		return true
	}
	if concreteTarget.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range concreteTarget.Types() {
			if !lowering.checkedPredicateTagDomainSeen(concreteSource, member, positive, seen) {
				return false
			}
		}
		return true
	}
	if concreteTarget.Flags()&checker.TypeFlagsObject == 0 ||
		isClassInstance(concreteTarget) ||
		lowering.isArrayType(concreteTarget) {
		return true
	}
	tag := lowering.fieldLiteral(concreteTarget, "kind")
	if tag == nil {
		// Set membership registers a checked view for the true side. A false answer
		// uses the set as a complete test, so outside members must be disjoint.
		if !positive {
			if tags := lowering.predicateKindSet(concreteTarget); len(tags) != 0 {
				for _, member := range flattenedMembers(concreteSource) {
					if member.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsNull|checker.TypeFlagsVoid) != 0 ||
						lowering.checker.IsTypeAssignableTo(member, concreteTarget) {
						continue
					}
					held := lowering.fieldLiteral(member, "kind")
					if held == nil ||
						lowering.tagHoldsAnyNumber(held) ||
						accessorSymbol(lowering.checker.GetPropertyOfType(member, "kind")) {
						return false
					}
					for _, wanted := range tags {
						if !tagLiteralsDistinct(wanted, held) {
							return false
						}
					}
				}
			}
		}
		return true
	} // Existing reification names untagged gaps.
	wanted, ok := predicateLiteral(tag)
	if !ok {
		return false
	}
	members := []*checker.Type{concreteSource}
	if concreteSource.Flags()&checker.TypeFlagsUnion != 0 {
		members = concreteSource.Types()
	}
	for _, member := range members {
		held := lowering.fieldLiteral(member, "kind")
		if held == nil && positive {
			if field := lowering.checker.GetPropertyOfType(
				member,
				"kind",
			); member.Flags()&checker.TypeFlagsPrimitive == 0 &&
				field != nil &&
				lowering.tagHoldsAnyNumber(lowering.checker.GetTypeOfSymbol(field)) &&
				!lowering.checker.IsTypeAssignableTo(member, concreteTarget) {
				return false
			}
			continue
		}
		if held == nil {
			return false
		}
		key, ok := predicateLiteral(held)
		if !ok {
			return false
		}
		// A member whose kind is a one-member enum's member holds any number, so the wanted value too.
		if positive &&
			lowering.tagHoldsAnyNumber(held) &&
			!lowering.checker.IsTypeAssignableTo(member, concreteTarget) {
			return false
		}
		if key == wanted && !lowering.checker.IsTypeAssignableTo(member, concreteTarget) {
			return false
		}
	}
	return true
}

// A direct predicate call names the declaration itself, through a bare name or a
// namespace/module binding. A structural value with the same member is not that
// binding; its predicate keeps the check carried by functionValue's forwarder.
func (lowering *lowering) directPredicateCallee(callee, declaration *ast.Node) bool {
	if declaration == nil || declaration.Kind != ast.KindFunctionDeclaration || declaration.Name() == nil {
		return false
	}
	unwrapped := ast.SkipParentheses(callee)
	switch unwrapped.Kind {
	case ast.KindIdentifier:
	case ast.KindPropertyAccessExpression:
		object := lowering.symbol(ast.SkipParentheses(unwrapped.Expression()))
		if object == nil ||
			object.Flags()&ast.SymbolFlagsModule == 0 ||
			object.Flags()&(ast.SymbolFlagsValue & ^ast.SymbolFlagsModule) != 0 {
			return false
		}
	default:
		return false
	}
	// symbol follows import and re-export aliases with GetAliasedSymbol and maps
	// the local declaration to its export symbol, on both sides of the comparison.
	symbol := lowering.symbol(unwrapped)
	return symbol != nil && symbol == lowering.symbol(declaration.Name())
}

func (lowering *lowering) checkedPredicateResult(
	call *ast.CallExpression,
	value ir.Expression,
	implementation, declaration *ast.Node,
) (ir.Expression, error) {
	resolved := lowering.checker.GetResolvedSignature(call.AsNode())
	if resolved == nil {
		return value, nil
	}
	declared := declaration
	if declared == nil {
		declared = resolved.Declaration()
	}
	// Inferred predicates still use their existing body proof admission path.
	if declared == nil || declared.Type() == nil || declared.Type().Kind != ast.KindTypePredicate {
		return value, nil
	}
	if declared.Kind != ast.KindFunctionDeclaration {
		if lowering.checkedPredicateBodyProven(declared.Type()) ||
			lowering.predicateParameter(declared.Type()) != nil ||
			lowering.checkedPredicateClosure(declared) {
			return value, nil
		}
		return nil, lowering.notYet(call.AsNode(), "a checked predicate without a named implementation")
	}
	implemented := implementation
	if implemented == nil {
		implemented = declared
	}
	if !lowering.checkedAssertionSource(declared) {
		return value, nil
	}
	claim := predicateOfSignature(lowering.checker, resolved)
	if claim == nil || (claim.Type() == nil &&
		(claim.Kind() != checker.TypePredicateKindAssertsIdentifier || len(declared.TypeParameters()) != 0)) {
		return nil, lowering.notYet(call.AsNode(), "a checked predicate without a reifiable target")
	}
	assertion := claim.Kind() == checker.TypePredicateKindAssertsIdentifier
	index := int(claim.ParameterIndex())
	directions := lowering.checkedPredicateDirections(call, claim)
	proven := lowering.checkedPredicateBodyProven(declared.Type())
	if declared.Body() == nil {
		proven = lowering.predicateOverloadProven(implemented, declared)
	}
	name := implemented.Name().Text()
	site := ir.PredicateCallCheck{Where: lowering.program.Where(call.AsNode()), Function: name}
	if declared.Body() == nil {
		site.Overload = lowering.predicateOverloadOrdinal(implemented, declared)
	}
	sourceName := "missing argument"
	var argumentType *checker.Type
	if index >= 0 && index < len(call.Arguments.Nodes) {
		argumentType = lowering.checker.GetTypeAtLocation(call.Arguments.Nodes[index])
		sourceName = lowering.checker.TypeToString(argumentType)
	}
	targetName := "truthy"
	if claim.Type() != nil {
		targetName = lowering.checker.TypeToString(claim.Type())
	}
	lowering.recordPredicateSite(&site, assertion, proven, directions, sourceName+" -> "+targetName)
	if proven {
		return value, nil
	}
	if !assertion {
		if use := lowering.checkedPredicateUnclassifiedUse(call); use != "" {
			return nil, lowering.notYet(
				call.AsNode(),
				"a checked predicate result "+use+", which its direction walk doesn't read",
			)
		}
	}
	invoked, ok := value.(ir.Call)
	if !ok || !lowering.directPredicateCallee(call.Expression, declared) {
		return nil, lowering.notYet(call.AsNode(), "an indirect call of a checked predicate")
	}
	if index < 0 || index >= len(invoked.Arguments) {
		return nil, lowering.notYet(call.AsNode(), "a checked predicate on a missing argument")
	}
	if (!assertion && invoked.Type() != ir.Boolean) || (assertion && invoked.Type() != 0) {
		return nil, lowering.notYet(call.AsNode(), "a checked predicate with a non-boolean result")
	}
	wrapper := len(lowering.result.Functions)
	// Same-named predicates may share this IR label: native keys include the
	// semantic body and resolved callee, so the label must not encode encounter order.
	lowering.result.Functions = append(
		lowering.result.Functions,
		ir.Function{Name: fmt.Sprintf("%s_predicate_check", name), Returns: invoked.Type()},
	)
	local := func(name string, of ir.Type) int {
		index := len(lowering.result.Locals)
		lowering.result.Locals = append(lowering.result.Locals, ir.Local{Name: name, Type: of, Function: wrapper})
		return index
	}
	arguments := []ir.Expression{}
	for index, argument := range invoked.Arguments {
		if undefined, ok := argument.(ir.Undefined); ok &&
			index < len(lowering.result.Functions[lowering.result.CallTargets(invoked)[0]].Parameters) {
			parameter := lowering.result.Functions[lowering.result.CallTargets(invoked)[0]].Parameters[index]
			undefined.Of = lowering.result.Locals[parameter].Type
			argument = undefined
			invoked.Arguments[index] = argument
		}
		parameter := local(fmt.Sprintf("argument_%d", index), argument.Type())
		lowering.result.Functions[wrapper].Parameters = append(lowering.result.Functions[wrapper].Parameters, parameter)
		arguments = append(arguments, ir.Read{Local: parameter, Of: argument.Type()})
	}
	checked := invoked
	checked.Arguments = arguments
	body := []ir.Statement{}
	var returned ir.Expression
	if assertion {
		body = append(body, ir.Evaluate{Value: checked})
	} else {
		result := local("result", ir.Boolean)
		body = append(body, ir.Declare{Local: result, Value: checked})
		returned = ir.Read{Local: result, Of: ir.Boolean}
	}
	source := lowering.checker.GetTypeOfSymbol(resolved.Parameters()[index])
	message := func(branch string) string {
		return fmt.Sprintf(
			"predicate %s at %s %s branch: source %s, target %s",
			name,
			site.Where,
			branch,
			sourceName,
			targetName,
		)
	}
	falseToo := directions&predicateFalse != 0
	// Over an open tag domain the false side is checked against the argument's own false remainder when
	// that remainder is closed (checkedPredicateClosedRemainder), so checkedPredicateCheck checks the true
	// side alone and the false check follows it. An open remainder can omit the false check when
	// every observation hands the argument on whole and its layout is safe.
	var remainder *checker.Type
	if falseToo && !assertion && claim.Type() != nil && !lowering.checkedPredicateTagDomain(source, claim.Type()) {
		// A set whose declared source fails the domain test keeps its stop, so a kind set skips the closed
		// remainder; the false-whole test (#vkg2c9v) then applies either way.
		if len(lowering.predicateKindSet(lowering.concrete(claim.Type()))) == 0 {
			remainder = lowering.checkedPredicateClosedRemainder(call, index)
		}
		falseToo = remainder == nil && !lowering.checkedPredicateFalseWhole(call, index)
	} else if falseToo && !assertion && claim.Type() != nil {
		// An untagged claim judged relative to its source checks its false side by the remainder's view
		// alone, at the false branch's first read (relativePredicateRemainder), so nothing is checked here.
		taken, relativePredicateRemainderError := lowering.relativePredicateRemainder(
			declared,
			call,
			index,
			source,
			claim.Type(),
		)
		if relativePredicateRemainderError != nil {
			return nil, relativePredicateRemainderError
		}
		falseToo = falseToo && !taken
	}
	check, checkedPredicateCheckError := lowering.checkedPredicateCheck(
		call.AsNode(),
		declared,
		arguments[index],
		source,
		claim.Type(),
		argumentType,
		returned,
		falseToo,
		local,
		message,
	)
	if checkedPredicateCheckError != nil {
		return nil, checkedPredicateCheckError
	}
	// Ruling 12 A, Language's reading adopted at 20:44:38Z on #bbssdcy:
	// evaluate and test the saved answer. On a never remainder, lowering_never_read.go
	// stops at the false branch's first read. A continuation without a read runs on.
	if remainder != nil && remainder.Flags()&checker.TypeFlagsNever == 0 {
		falseBranch := ir.If{Condition: ir.Unary{Operator: ir.Not, Operand: returned}}
		failure := ir.Panic{Message: ir.StringConstant{Index: lowering.constant(message("false"))}}
		setup, membership, predicateMembershipHeldError := lowering.predicateMembershipHeld(
			call.AsNode(),
			declared,
			arguments[index],
			source,
			remainder,
			local,
		)
		if predicateMembershipHeldError != nil {
			return nil, predicateMembershipHeldError
		}
		falseBranch.Then = append(
			setup,
			ir.If{Condition: ir.Unary{Operator: ir.Not, Operand: membership}, Then: []ir.Statement{failure}},
		)
		check = append(check, falseBranch)
	}
	body = append(body, check...)
	body = append(body, ir.Return{Value: returned})
	lowering.result.Functions[wrapper].Body = body
	return ir.Call{Function: wrapper, Arguments: invoked.Arguments, Returns: invoked.Type()}, nil
}

// recordPredicateSite counts a checked call's directions into PredicateChecks and keeps its site: each
// direction is proven, checked where the call's direction walk says a caller narrows on it, or
// unobservable. An asserts claim has one direction.
//
// Mutates: site is the call's check, given each direction's report before it's kept.
func (lowering *lowering) recordPredicateSite(
	site *ir.PredicateCallCheck,
	assertion, proven bool,
	directions predicateTruth,
	reason string,
) {
	for _, direction := range []predicateTruth{predicateTrue, predicateFalse} {
		if assertion && direction == predicateFalse {
			continue
		}
		branch := "true"
		if direction == predicateFalse {
			branch = "false"
		}
		if assertion {
			branch = "asserts"
		}
		report := ir.PredicateDirectionCheck{Direction: branch, Reason: reason}
		switch {
		case proven:
			report.Status = "proven"
			lowering.result.PredicateChecks.Proven++
		case directions&direction != 0:
			report.Status = "checked"
			lowering.result.PredicateChecks.Checked++
		default:
			report.Status = "unobservable"
			lowering.result.PredicateChecks.Unobservable++
		}
		site.Directions = append(site.Directions, report)
	}
	lowering.result.PredicateChecks.Sites = append(lowering.result.PredicateChecks.Sites, *site)
}

// Rulings.md row 158(b), Nov 29: a checked assertion that drops only nullish arms checks definedness alone.
func (lowering *lowering) checkedAssertionDropsNullish(source, target *checker.Type) bool {
	concreteSource, concreteTarget := lowering.concrete(source), lowering.concrete(target)
	present := filterUnionView(lowering.checker, concreteSource, func(member *checker.Type) bool {
		return member.Flags() != checker.TypeFlagsUndefined && member.Flags() != checker.TypeFlagsNull
	})
	return present != concreteSource && checker.CheckerIsTypeIdenticalTo(lowering.checker, present, concreteTarget)
}

// checkedPredicateCheck is the one check a checked predicate's claim gets, wherever it's checked: at
// a direct call (checkedPredicateResult) and in the value a predicate becomes (functionValue). result
// is the predicate's boolean, or nil for an asserts predicate, whose claim holds once it returns.
// argument is the value the claim names, and argumentType is its type before the call.
// The true side is always checked, and the false side only
// where falseToo says a caller narrows on it.
func (lowering *lowering) checkedPredicateCheck(
	node, declaration *ast.Node,
	argument ir.Expression,
	source, target, argumentType *checker.Type,
	result ir.Expression,
	falseToo bool,
	local func(string, ir.Type) int,
	message func(branch string) string,
) ([]ir.Statement, error) {
	// The truthiness check is only an asserts claim, so a typeless non-asserts caller stops instead of silently getting
	// an asserts check.
	if target == nil && (result != nil || falseToo) {
		return nil, lowering.notYet(node, "a checked predicate without a reifiable target")
	}
	// A condition assertion checks the saved argument, not a structural target.
	if target == nil {
		membership := ir.Truthy{Value: argument}
		return []ir.Statement{ir.If{
			Condition: ir.Unary{Operator: ir.Not, Operand: membership},
			Then: []ir.Statement{
				ir.Panic{Message: ir.StringConstant{Index: lowering.constant(message("asserts"))}},
			},
		}}, nil
	}
	if result == nil &&
		!falseToo &&
		argumentType != nil &&
		lowering.checkedAssertionDropsNullish(argumentType, target) {
		return []ir.Statement{ir.Evaluate{Value: ir.Coalesce{
			Value: argument,
			Panic: ir.StringConstant{Index: lowering.constant(message("asserts"))},
			Of:    argument.Type().Present(),
		}}}, nil
	}
	if falseToo && !lowering.checkedPredicateTagDomain(source, target) {
		return nil, lowering.notYet(node, "checked predicate membership over an open tag domain")
	}
	// lowering_enum_tag_flow.go's hazards hold here too: a singleton open enum tag reads as a literal. A tag
	// another member can hold proves no layout, so on the true branch the target is a checked view:
	// predicateMembership registers its fields, as a .ts cast does, and a lying tag stops at the first
	// field read (#k1t2wp9). A false branch has no view to read through, so it stays pending. The view
	// is keyed by the target's type across the program, so a read narrowed by a call through a
	// predicate's value reads through it too.
	if (lowering.enumTagHazardOf(source, "kind") != enumTagNoHazard ||
		!lowering.checkedPredicateTagProvesLayout(source, target)) &&
		falseToo {
		return nil, lowering.notYet(node, "checked predicate membership by an enum tag another member can hold")
	}
	// A branded supertype's membership is only that the value is an object, so its negation would stop
	// every honest false (#c7w6j0y): its false side stays pending.
	if falseToo && lowering.brandedMembership(target, map[*checker.Type]bool{}) {
		return nil, lowering.notYet(node, "checked predicate membership of a branded supertype on its false branch")
	}
	// A false side tests the membership as a boolean, so an untagged target judged relative to its source,
	// whose refined fields are read through checks that stop, is taken only where a failed check stops
	// (relativePredicateMembership). With a false side it keeps predicateMembership's road.
	var setup []ir.Statement
	var membership ir.Expression
	var membershipError error
	if falseToo {
		setup, membership, membershipError = lowering.predicateMembership(
			declaration,
			argument,
			source,
			target,
			local,
			0,
			true,
		)
	} else {
		setup, membership, membershipError = lowering.predicateMembershipHeld(
			node,
			declaration,
			argument,
			source,
			target,
			local,
		)
	}
	if membershipError != nil {
		return nil, membershipError
	}
	failure := func(branch string, condition ir.Expression) ir.Statement {
		return ir.If{
			Condition: condition,
			Then:      []ir.Statement{ir.Panic{Message: ir.StringConstant{Index: lowering.constant(message(branch))}}},
		}
	}
	if result == nil {
		return append(
			append([]ir.Statement{}, setup...),
			failure("asserts", ir.Unary{Operator: ir.Not, Operand: membership}),
		), nil
	}
	check := ir.If{Condition: result, Then: append(
		append([]ir.Statement{}, setup...),
		failure("true", ir.Unary{Operator: ir.Not, Operand: membership}),
	)}
	if falseToo {
		check.Else = append(append([]ir.Statement{}, setup...), failure("false", membership))
	}
	return []ir.Statement{check}, nil
}

// checkedPredicateDeclaration is whether declaration is a predicate R-T80 checks at a direct call: a
// named .ts function claiming a predicate its body doesn't prove, with a body or an implementation.
// The direct call checks it, the value it becomes checks it (functionValue), and a program where it
// escapes as a value walks its false side (predicate_false_flow.go).
func (lowering *lowering) checkedPredicateDeclaration(declaration *ast.Node) bool {
	return declaration != nil &&
		declaration.Kind == ast.KindFunctionDeclaration &&
		declaration.Type() != nil &&
		declaration.Type().Kind == ast.KindTypePredicate &&
		(declaration.Body() != nil || lowering.censusImplementation(declaration) != nil) &&
		lowering.checkedAssertionSource(declaration) &&
		!lowering.checkedPredicateBodyProven(declaration.Type())
}

// checkedPredicateForwarder is the body of the value a checked predicate becomes (#vdt9f1q, ruled
// Oct 25): functionValue's one forwarder, which every road to the value goes through, so the check
// travels with it into an argument, a field, an alias or a return. It checks the predicate's own
// claim, its true side or an asserts on return, at every call through the value; the false side is
// the walk's (predicate_false_flow.go). forwarder is the forwarder's index, already in the result,
// and call is its call of the predicate. A target that isn't a checked predicate gets no body here.
// It's no call site, so PredicateChecks, which counts the calls R-T80 checks, doesn't count it.
func (lowering *lowering) checkedPredicateForwarder(
	node *ast.Node,
	symbol *ast.Symbol,
	forwarder int,
	call ir.Call,
) ([]ir.Statement, bool, error) {
	var declaration *ast.Node
	if symbol != nil {
		for _, candidate := range symbol.Declarations() {
			if candidate.Body() != nil && lowering.checkedPredicateDeclaration(candidate) {
				declaration = candidate
			}
		}
	}
	if declaration == nil {
		return nil, false, nil
	}
	if len(declaration.TypeParameters()) != 0 {
		return nil, false, lowering.notYet(node, "a checked generic predicate used as a value")
	}
	signature := lowering.checker.GetSignatureFromDeclaration(declaration)
	claim := predicateOfSignature(lowering.checker, signature)
	if claim == nil || (claim.Type() == nil && claim.Kind() != checker.TypePredicateKindAssertsIdentifier) {
		return nil, false, lowering.notYet(node, "a checked predicate without a reifiable target")
	}
	assertion := claim.Kind() == checker.TypePredicateKindAssertsIdentifier
	index := int(claim.ParameterIndex())
	if index < 0 || index >= len(call.Arguments) || index >= len(signature.Parameters()) {
		return nil, false, lowering.notYet(node, "a checked predicate on a missing argument")
	}
	if (!assertion && call.Returns != ir.Boolean) || (assertion && call.Returns != 0) {
		return nil, false, lowering.notYet(node, "a checked predicate with a non-boolean result")
	}
	name := declaration.Name().Text()
	where := lowering.program.Where(declaration)
	source := lowering.checker.GetTypeOfSymbol(signature.Parameters()[index])
	sourceName, targetName := lowering.checker.TypeToString(source), "truthy"
	if claim.Type() != nil {
		targetName = lowering.checker.TypeToString(claim.Type())
	}
	local := func(name string, of ir.Type) int {
		index := len(lowering.result.Locals)
		lowering.result.Locals = append(lowering.result.Locals, ir.Local{Name: name, Type: of, Function: forwarder})
		return index
	}
	body, checkedPredicateValueBodyError := lowering.checkedPredicateValueBody(
		node,
		declaration,
		call,
		call.Arguments[index],
		source,
		claim.Type(),
		assertion,
		local,
		func(
			branch string,
		) string {
			return fmt.Sprintf(
				"predicate %s used as a value, declared at %s, %s branch: source %s, target %s",
				name,
				where,
				branch,
				sourceName,
				targetName,
			)
		},
	)
	if checkedPredicateValueBodyError != nil {
		return nil, false, checkedPredicateValueBodyError
	}
	return body, true, nil
}

// checkedPredicateValueBody is the body of a checked closure, a value that stands for a predicate and
// checks its claim: it makes call, the call of the predicate it stands for, and checks the claim's true
// side, or an asserts on return, against argument, the value the claim names, before it hands the answer
// on. A lie stops there, loudly. Every checked closure is built by it: the forwarder a checked
// predicate's value is (checkedPredicateForwarder) and the closure a predicate parameter becomes where
// it's passed (checkedPredicateParameterValue), so the two check alike. The false side is the walk's
// (predicate_false_flow.go).
func (lowering *lowering) checkedPredicateValueBody(
	node, declaration *ast.Node,
	call, argument ir.Expression,
	source, target *checker.Type,
	assertion bool,
	local func(string, ir.Type) int,
	message func(branch string) string,
) ([]ir.Statement, error) {
	body := []ir.Statement{}
	var result ir.Expression
	if assertion {
		body = append(body, ir.Evaluate{Value: call})
	} else {
		held := local("result", ir.Boolean)
		body = append(body, ir.Declare{Local: held, Value: call})
		result = ir.Read{Local: held, Of: ir.Boolean}
	}
	check, checkedPredicateCheckError := lowering.checkedPredicateCheck(
		node,
		declaration,
		argument,
		source,
		target,
		source,
		result,
		false,
		local,
		message,
	)
	if checkedPredicateCheckError != nil {
		return nil, checkedPredicateCheckError
	}
	body = append(body, check...)
	return append(body, ir.Return{Value: result}), nil
}

// checkedPredicateClosure is whether declaration is an arrow or a function expression in .ts claiming
// `x is T` with a body that doesn't prove it (#1w5bve2, ruled Oct 27). R-T80 admits it, and the
// closure is the value, so it checks its own claim at each return (checkedPredicateReturn): every call
// of it, direct, through a value or as an argument, runs the check, and the check is never erased. An
// asserts claim, a generic, an async or generator body, a claim on this, and a claimed parameter the
// body assigns stay refused. The claim is its own annotation, or, for one its producer returns under a
// written claim, that claim (checkedPredicateClaimNode, road (B) on #fx9waqy).
func (lowering *lowering) checkedPredicateClosure(declaration *ast.Node) bool {
	if declaration == nil ||
		declaration.Kind != ast.KindArrowFunction && declaration.Kind != ast.KindFunctionExpression {
		return false
	}
	annotation := lowering.checkedPredicateClaimNode(declaration)
	if annotation == nil {
		return lowering.checkedInferredArrowSlot(declaration) != nil
	}
	if annotation.AsTypePredicateNode().AssertsModifier != nil || annotation.AsTypePredicateNode().Type == nil {
		return false
	}
	if declaration.Body() == nil ||
		len(declaration.TypeParameters()) != 0 ||
		ast.HasSyntacticModifier(declaration, ast.ModifierFlagsAsync) ||
		declaration.Kind == ast.KindFunctionExpression && declaration.AsFunctionExpression().AsteriskToken != nil {
		return false
	}
	// A body proof is read only off the closure's own annotation: a written claim's annotation sits on the
	// producer's result type, which has no body, so the closure checks it.
	if !lowering.checkedAssertionSource(declaration) ||
		annotation == declaration.Type() && lowering.checkedPredicateBodyProven(annotation) {
		return false
	}
	parameter := lowering.checkedPredicateClaimed(declaration)
	if parameter == nil {
		return false
	}
	// The claim names the argument, so a body that assigns the parameter would check another value.
	symbol := lowering.symbol(parameter.Name())
	assigned := false
	var writes ast.Visitor
	writes = func(node *ast.Node) bool {
		if node.Kind == ast.KindIdentifier && ast.IsAssignmentTarget(node) && lowering.valueSymbol(node) == symbol {
			assigned = true
		}
		return assigned || node.ForEachChild(writes)
	}
	declaration.Body().ForEachChild(writes)
	return !assigned
}

// checkedPredicateClosureCallee is whether callee can only be the checked closure declaration: a const
// name whose initializer is the closure itself. A let, a namespace export or a field could hold any
// function of the closure's type by the time it's called, an ambient predicate whose claim nobody
// checks among them, so a call through one stays an indirect call (mutable.ts).
func (lowering *lowering) checkedPredicateClosureCallee(callee, declaration *ast.Node) bool {
	if !lowering.checkedPredicateClosure(declaration) || callee.Kind != ast.KindIdentifier {
		return false
	}
	holder := declaration.Parent
	for holder != nil && holder.Kind == ast.KindParenthesizedExpression {
		holder = holder.Parent
	}
	if holder == nil ||
		holder.Kind != ast.KindVariableDeclaration ||
		holder.Parent == nil ||
		holder.Parent.Flags&ast.NodeFlagsConst == 0 ||
		holder.Name() == nil ||
		holder.Name().Kind != ast.KindIdentifier {
		return false
	}
	symbol := lowering.symbol(callee)
	return symbol != nil && symbol == lowering.symbol(holder.Name())
}

// checkedPredicateClaimed is the parameter a predicate's claim names, when it's a plain identifier. A
// claim written on a producer's result type names that type's parameter, which is this function's at the
// same position.
func (lowering *lowering) checkedPredicateClaimed(declaration *ast.Node) *ast.Node {
	annotation := lowering.checkedPredicateClaimNode(declaration)
	if annotation == nil {
		if lowering.checkedInferredArrowSlot(declaration) != nil {
			return declaration.Parameters()[0]
		}
		return nil
	}
	name := annotation.AsTypePredicateNode().ParameterName
	if name == nil || name.Kind != ast.KindIdentifier {
		return nil
	}
	parameters := declaration.Parameters()
	if annotation != declaration.Type() {
		index := -1
		for position, written := range annotation.Parent.Parameters() {
			if written.Name() != nil &&
				written.Name().Kind == ast.KindIdentifier &&
				written.Name().Text() == name.Text() {
				index = position
			}
		}
		if index < 0 || index >= len(parameters) {
			return nil
		}
		parameters = parameters[index : index+1]
		name = parameters[0].Name()
		if name == nil || name.Kind != ast.KindIdentifier {
			return nil
		}
	}
	for _, parameter := range parameters {
		// A default replaces an undefined argument before the body runs, so the local the check
		// would read isn't the value the caller narrows (Lower, on #1w5bve2): such a claim stays refused.
		if parameter.Name() != nil &&
			parameter.Name().Kind == ast.KindIdentifier &&
			parameter.Name().Text() == name.Text() &&
			parameter.AsParameterDeclaration().DotDotDotToken == nil &&
			parameter.Initializer() == nil {
			return parameter
		}
	}
	return nil
}

// checkedPredicateReturn is a return of value from function, which, when function is a checked
// closure, checks the claim's true side before it returns: a lying true stops with the located
// message. The false side is the walk's (#1761dah), as for a predicate's value (#vdt9f1q).
func (lowering *lowering) checkedPredicateReturn(
	function, site *ast.Node,
	value ir.Expression,
) ([]ir.Statement, error) {
	inferred := lowering.checkedInferredArrowSlot(function)
	if inferred == nil && !lowering.checkedPredicateClosure(function) {
		return []ir.Statement{ir.Return{Value: value}}, nil
	}
	if value.Type() != ir.Boolean {
		return nil, lowering.notYet(site, "a checked predicate with a non-boolean result")
	}
	var parameter *ast.Node
	var target *checker.Type
	if inferred != nil {
		parameter, target = function.Parameters()[0], inferred.Type()
	} else {
		parameter = lowering.checkedPredicateClaimed(function)
		target = lowering.checker.GetTypeAtLocation(
			lowering.checkedPredicateClaimNode(function).AsTypePredicateNode().Type,
		)
	}
	local, isLocal := lowering.locals[lowering.symbol(parameter.Name())]
	if !isLocal {
		return nil, lowering.notYet(site, "a checked predicate whose parameter isn't a local")
	}
	source := lowering.checker.GetTypeAtLocation(parameter.Name())
	name := "an arrow"
	if function.Kind == ast.KindFunctionExpression {
		name = "a function expression"
	}
	if holder := function.Parent; holder != nil &&
		holder.Kind == ast.KindVariableDeclaration &&
		holder.Name() != nil &&
		holder.Name().Kind == ast.KindIdentifier {
		name = holder.Name().Text()
	}
	where := lowering.program.Where(function)
	sourceName, targetName := lowering.checker.TypeToString(source), lowering.checker.TypeToString(target)
	add := func(name string, of ir.Type) int {
		index := len(lowering.result.Locals)
		lowering.result.Locals = append(
			lowering.result.Locals,
			ir.Local{Name: name, Type: of, Function: lowering.functionIndex},
		)
		return index
	}
	held := add("result", ir.Boolean)
	result := ir.Read{Local: held, Of: ir.Boolean}
	check, checkedPredicateCheckError := lowering.checkedPredicateCheck(site, function, ir.Read{
		Local: local,
		Of:    lowering.result.Locals[local].Type,
	}, source, target, nil, result, false, add, func(branch string) string {
		return fmt.Sprintf(
			"predicate %s, declared at %s, %s branch: source %s, target %s",
			name,
			where,
			branch,
			sourceName,
			targetName,
		)
	})
	if checkedPredicateCheckError != nil {
		return nil, checkedPredicateCheckError
	}
	statements := append([]ir.Statement{ir.Declare{Local: held, Value: value}}, check...)
	return append(statements, ir.Return{Value: result}), nil
}
