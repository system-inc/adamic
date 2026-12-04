package lower

import (
	"slices"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// freshOrWidened is widened for a value at a site, but a fresh one: a container made right there and
// held by nothing else (freshValue) can't be written through another name, so its own slots are
// covariant, and only what's inside it, held elsewhere too, is walked as a view. A function written
// there is fresh the same way for what each call returns, when its own body makes every result
// (freshFunctionWidened), and so is the copy a native map makes with such a callback
// (freshContainerWidened).
func (lowering *lowering) freshOrWidened(value *ast.Node, valueType *checker.Type, contextual *checker.Type) *widening {
	node := ast.SkipParentheses(value)
	own := lowering.contextualGenericType(node, valueType)
	// A numeric enum read narrowed to never has a non-returning IR check at this exact site.
	// It cannot write a value into the contextual slot, including a closed string-enum slot.
	if own.Flags()&checker.TypeFlagsNever != 0 && lowering.enumNeverIdentity(node, map[*ast.Node]bool{}) != nil {
		return nil
	}
	// A slot is a literal one by its enum part alone (openEnumSlot), so a whole enum beside an object, as in
	// `CompilerOptions | BuilderFileEmit`, is open.
	targetLiteral := (contextual.Flags()&checker.TypeFlagsNumberLiteral != 0 ||
		lowering.numericEnum(lowering.enumIdentity(contextual))) && !lowering.openEnumSlot(contextual)
	if targetLiteral {
		// A const alias of a member proves it, and so does the program's own comparison of a const local
		// before the write (enumComparedMember, Adamic's ruling of Nov 19 on #snypn8c).
		if declared := lowering.enumStoredType(node); declared != nil {
			if lowering.openNumericEnumType(declared) &&
				!lowering.enumMemberOrigin(node, lowering.enumIdentity(declared), map[*ast.Node]bool{}) &&
				!lowering.enumComparedMember(node, lowering.enumIdentity(declared), contextual) {
				return &widening{source: declared, target: contextual, enum: true}
			}
		}
	}
	if found := lowering.flagMemberWidened(
		node,
		contextual,
	); found != nil && !lowering.numericEnum(lowering.enumIdentity(found.target)) {
		return found
	}
	if target := lowering.flagTarget(contextual); target != nil && lowering.flagDomain(node, target) {
		return nil
	}
	switch node.Kind {
	case ast.KindObjectLiteralExpression:
		if lowering.freshObjectLiteral(node) {
			return nil
		}
	case ast.KindArrayLiteralExpression:
		// Made as the type it's written into, held by nothing else: its own parts are sites.
		return nil
	case ast.KindArrowFunction, ast.KindFunctionExpression:
		// A function written right here has no handle but the slot, so it's only ever called as the slot
		// sees it, and when every value it returns is made in its own body and stored nowhere, each call's
		// result is new, as a literal's own method's is (literalMethodRefusal): its own slots are covariant,
		// and only what they hold is a view (freshFunctionWidened, #k8ed1f2, Adamic's ruling). Any other
		// function is judged by its type below.
		// Only where today's walk refuses: an arrow whose own type the slot already holds whole (one written
		// `(): ScriptTargetFeatures =>`) is let through as before, and its returns stop at their own sites.
		if lowering.widened(own, contextual, map[[2]*checker.Type]bool{}) != nil {
			if found, judged := lowering.freshFunctionWidened(node, own, contextual); judged {
				return found
			}
		}
	case ast.KindConditionalExpression:
		// Either branch is the value: each judged as it is.
		conditional := node.AsConditionalExpression()
		for _, branch := range []*ast.Node{conditional.WhenTrue, conditional.WhenFalse} {
			if found := lowering.freshOrWidened(
				branch,
				lowering.checker.GetTypeAtLocation(branch),
				contextual,
			); found != nil {
				if found.viewed == nil {
					found.viewed = lowering.checker.GetTypeAtLocation(branch)
				}
				return found
			}
		}
		return nil
	case ast.KindBinaryExpression:
		binary := node.AsBinaryExpression()
		switch binary.OperatorToken.Kind {
		case ast.KindEqualsToken:
			// A fresh literal held only by the chain's targets, each declaring what the slot reads
			// (freshAssignmentHandles). Anything else is judged by its own type below.
			if lowering.freshAssignmentHandles(node, contextual) {
				return nil
			}
		case ast.KindBarBarToken, ast.KindQuestionQuestionToken:
			// Either operand is the value, as a conditional's branches are: each judged as it is, so
			// a fresh one keeps its freshness (#r11wppy). The left keeps its own type: no truthy
			// narrowing is invented for it, so a left that refuses on its own still refuses.
			for _, operand := range []*ast.Node{binary.Left, binary.Right} {
				if found := lowering.freshOrWidened(
					operand,
					lowering.checker.GetTypeAtLocation(operand),
					contextual,
				); found != nil {
					if found.viewed == nil {
						found.viewed = lowering.checker.GetTypeAtLocation(operand)
					}
					return found
				}
			}
			return nil
		case ast.KindAmpersandAmpersandToken:
			// Only the right is the value, and the left reaches the result only by its falsy arms
			// (andLeftOperand, falsyArms), so the left is judged by those, and not at all when it has none,
			// and the right as itself, as || judges each operand: a fresh one keeps its freshness (#k8ed1f2,
			// applying #7n03qzg). moduleNameResolver.ts's `resolved && { ... }` is a literal made right
			// there, or undefined. It's consulted only where today's walk of the whole value refuses: judging each
			// operand on its own reaches operands that walk never judged (an enum literal, a field read), so an
			// && the walk lets through is let through as before.
			if lowering.widened(own, contextual, map[[2]*checker.Type]bool{}) == nil {
				return nil
			}
			if falsy := lowering.falsyArms(lowering.checker.GetTypeAtLocation(binary.Left)); falsy != nil {
				if found := lowering.freshOrWidened(binary.Left, falsy, contextual); found != nil {
					if found.viewed == nil {
						found.viewed = falsy
					}
					return found
				}
			}
			if found := lowering.freshOrWidened(
				binary.Right,
				lowering.checker.GetTypeAtLocation(binary.Right),
				contextual,
			); found != nil {
				if found.viewed == nil {
					found.viewed = lowering.checker.GetTypeAtLocation(binary.Right)
				}
				return found
			}
			return nil
		}
	}
	visited := map[[2]*checker.Type]bool{}
	if !lowering.freshValue(node) {
		return lowering.widened(own, contextual, visited)
	}
	return lowering.freshContainerWidened(own, contextual, lowering.freshMapCallback(node), visited)
}

// freshContainerWidened judges a container made at the site (freshValue, or an array literal a fresh
// function returns) seen as contextual: no other name writes its own slots, so they're covariant, and an
// array, tuple, map or set pairing one in contextual is judged by its elements as views (widenedArguments),
// anything else by widened. mapped is a native map's callback that's fresh for what each call returns
// (freshMapCallback), or nil. The copy's elements are then exactly what the callback returns, each a value
// made in it, so each is judged as made at the site against the slot's element (madeAtSiteWidened), never
// by map's own element type, which tsc infers from the callback's return and not from the slot. Any other
// copy (slice, filter, concat, Array.from, a new Map) holds elements something else holds too, and is
// walked as a view of them (#k8ed1f2, Adamic's ruling).
func (lowering *lowering) freshContainerWidened(
	own *checker.Type,
	contextual *checker.Type,
	mapped *ast.Node,
	visited map[[2]*checker.Type]bool,
) *widening {
	definedOwn, definedContextual := lowering.withoutUndefined(own), lowering.withoutUndefined(contextual)
	for _, viewed := range lowering.containers(definedContextual) {
		for _, inside := range lowering.containers(definedOwn) {
			if !lowering.sameContainer(inside, viewed) {
				continue
			}
			if mapped != nil &&
				!checker.IsTupleType(viewed) &&
				len(lowering.checker.GetTypeArguments(viewed)) == 1 &&
				lowering.widenedArguments(inside, viewed, false, nil, map[[2]*checker.Type]bool{}) != nil {
				// Only where today's walk of the copy's elements refuses, so a copy it already lets through
				// is judged as before.
				element := lowering.checker.GetTypeArguments(viewed)[0]
				for _, returned := range siteResults(mapped) {
					if found := lowering.madeAtSiteWidened(returned, element, visited); found != nil {
						return found
					}
				}
				return nil
			}
			return lowering.widenedArguments(inside, viewed, false, nil, visited)
		}
	}
	return lowering.widened(definedOwn, definedContextual, visited)
}

// freshMapCallback is a native map's callback when it's written at the call and fresh for what each call
// returns (freshFunction), or nil. Only freshValue's copies reach it, so a map here is already proved an
// Array's or a ReadonlyArray's own (#k8ed1f2, Adamic's ruling).
func (lowering *lowering) freshMapCallback(node *ast.Node) *ast.Node {
	if node.Kind != ast.KindCallExpression {
		return nil
	}
	call := node.AsCallExpression()
	callee := ast.SkipParentheses(call.Expression)
	if callee.Kind != ast.KindPropertyAccessExpression ||
		callee.AsPropertyAccessExpression().Name().Text() != "map" ||
		len(call.Arguments.Nodes) == 0 {
		return nil
	}
	callback := ast.SkipParentheses(call.Arguments.Nodes[0])
	if !lowering.freshFunction(callback) {
		return nil
	}
	return callback
}

// madeAtSiteWidened judges a value a fresh function returns (freshFunction) against target, what the slot
// says each call gives: a conditional by each branch, the first finding winning; an object literal by what
// its own slots hold, since nothing else holds the slots themselves; an array literal by its elements, as
// freshContainerWidened judges a copy's; and a new Map, Set or Array or a native copy as freshOrWidened
// judges one at its own site. The literal is judged here, against target, rather than left to its own
// sites as freshOrWidened leaves one: inside a map callback, the literal's sites see map's element type,
// which tsc takes from the callback's own return, so `holders.map(h => ({ inner: h.dogs }))` written into
// `{ inner: Animal[] }[]` would judge h.dogs as a Dog[] and let a held Dog[] out as a writable Animal[].
// Judged here, h.dogs is a view of Animal[], and refused. A slot member that isn't an object, or that
// has an index signature, is judged by widened, the walk it had before (#k8ed1f2, Adamic's ruling).
func (lowering *lowering) madeAtSiteWidened(
	value *ast.Node,
	target *checker.Type,
	visited map[[2]*checker.Type]bool,
) *widening {
	bare := ast.SkipParentheses(value)
	own := lowering.checker.GetTypeAtLocation(bare)
	switch bare.Kind {
	case ast.KindConditionalExpression:
		conditional := bare.AsConditionalExpression()
		for _, branch := range []*ast.Node{conditional.WhenTrue, conditional.WhenFalse} {
			if found := lowering.madeAtSiteWidened(branch, target, visited); found != nil {
				return found
			}
		}
		return nil
	case ast.KindObjectLiteralExpression:
		if !lowering.freshObjectLiteral(bare) {
			return lowering.widened(own, target, visited)
		}
		for _, member := range lowering.literalSlotMembers(bare, target) {
			var found *widening
			if !lowering.structured(member) || len(lowering.checker.GetIndexInfosOfType(member)) > 0 {
				found = lowering.widened(own, member, visited)
			} else {
				found = lowering.widenedProperties(own, member, nil, nil, true, visited)
			}
			if found != nil {
				return found
			}
		}
		return nil
	case ast.KindArrayLiteralExpression:
		return lowering.freshContainerWidened(own, target, nil, visited)
	}
	return lowering.freshOrWidened(bare, own, target)
}

// freshValue reports whether an expression makes a container nothing else holds: a copy (slice,
// filter, map, concat, Array.from) or a new Map, Set or Array.
func (lowering *lowering) freshValue(node *ast.Node) bool {
	switch node.Kind {
	case ast.KindNewExpression:
		callee := node.AsNewExpression().Expression
		return lowering.isLibraryGlobal(callee, "Map") ||
			lowering.isLibraryGlobal(callee, "Set") ||
			lowering.isLibraryGlobal(callee, "Array")
	case ast.KindCallExpression:
		callee := ast.SkipParentheses(node.AsCallExpression().Expression)
		if callee.Kind != ast.KindPropertyAccessExpression {
			return false
		}
		access := callee.AsPropertyAccessExpression()
		method := access.Name().Text()
		if method == "from" {
			return lowering.isLibraryGlobal(access.Expression, "Array")
		}
		switch method {
		case "slice", "filter", "map", "concat":
			// Under ?. the receiver reads with its undefined, but the call runs only when it's there, so
			// x?.map(f) is undefined, which holds nothing, or native map's new array: the receiver is read
			// without null and undefined, and is still an Array or a ReadonlyArray or it's no copy
			// (#k8ed1f2, applying #7n03qzg).
			receiver := lowering.checker.GetTypeAtLocation(access.Expression)
			if access.QuestionDotToken != nil {
				receiver = lowering.checker.GetNonNullableType(receiver)
			}
			return lowering.isArrayType(receiver) || lowering.isLibraryType(receiver, "ReadonlyArray")
		}
	}
	return false
}

// isExpression reports whether a node is one a value can be: anything but a statement, a declaration,
// a name being declared or a type.
func (lowering *lowering) isExpression(node *ast.Node) bool {
	return ast.IsExpression(node) && !ast.IsPartOfTypeNode(node)
}

// hasTypeAncestor catches literals inside types that IsPartOfTypeNode does not classify, such as
// the string in X["literal"]. Those name types, not runtime reads. A statement or declaration ends
// the search so a value in its initializer or body is judged in its own context.
// IsTypeNodeKind's extra AnyKeyword, UnknownKeyword, NumberKeyword, BigIntKeyword, ObjectKeyword,
// BooleanKeyword, StringKeyword, SymbolKeyword, VoidKeyword, UndefinedKeyword, NeverKeyword and
// IntrinsicKeyword hold no expressions; neither do JSDocAllType, JSDocNullableType,
// JSDocNonNullableType, JSDocOptionalType or JSDocVariadicType. In its TypePredicate..ImportType
// range, TypePredicate, TypeReference, FunctionType, ConstructorType, TypeQuery, TypeLiteral,
// ArrayType, TupleType, OptionalType, RestType, UnionType, IntersectionType, ConditionalType,
// InferType, ParenthesizedType, ThisType, TypeOperator, IndexedAccessType, MappedType, LiteralType,
// NamedTupleMember, TemplateLiteralType, TemplateLiteralTypeSpan and ImportType are erased,
// including TypeQuery's names and LiteralType's literal expressions. ExpressionWithTypeArguments
// alone can wrap an evaluated expression: a class heritage's base. Its type arguments still erase.
func hasTypeAncestor(node *ast.Node) bool {
	child := node
	for parent := node.Parent; parent != nil; parent = parent.Parent {
		if parent.Kind == ast.KindExpressionWithTypeArguments && parent.Expression() == child {
			return false
		}
		if ast.IsTypeNode(parent) {
			return true
		}
		if ast.IsStatement(parent) || ast.IsDeclaration(parent) {
			return false
		}
		child = parent
	}
	return false
}

// impliedTarget is the type tsc gave what a value with no type written for it goes into, or nil: a
// conditional's (or ??'s, ||'s, &&'s) own type for its branches, an array literal's element type for
// its elements, and a function's inferred result for what it returns.
func (lowering *lowering) impliedTarget(node *ast.Node) *checker.Type {
	child := node
	for child.Parent != nil && child.Parent.Kind == ast.KindParenthesizedExpression {
		child = child.Parent
	}
	parent := child.Parent
	if parent == nil {
		return nil
	}
	switch parent.Kind {
	case ast.KindConditionalExpression:
		if context := lowering.callableContext(parent); context != nil {
			return context
		}
		if conditional := parent.AsConditionalExpression(); conditional.WhenTrue == child ||
			conditional.WhenFalse == child {
			return lowering.impliedExpressionTarget(parent)
		}
	case ast.KindBinaryExpression:
		switch parent.AsBinaryExpression().OperatorToken.Kind {
		case ast.KindQuestionQuestionToken, ast.KindBarBarToken, ast.KindAmpersandAmpersandToken:
			if context := lowering.callableContext(parent); context != nil {
				return context
			}
			if contextual := lowering.slotType(
				parent,
			); contextual != nil && lowering.isArrayType(lowering.withoutUndefined(contextual)) {
				return contextual
			}
			return lowering.impliedExpressionTarget(parent)
		}
	case ast.KindArrayLiteralExpression:
		return lowering.impliedExpressionTarget(parent)
	case ast.KindReturnStatement, ast.KindArrowFunction:
		if parent.Kind == ast.KindArrowFunction && parent.AsArrowFunction().Body != child {
			return nil
		}
		function := parent
		for function != nil && !ast.IsFunctionLike(function) {
			function = function.Parent
		}
		if function == nil {
			return nil
		}
		return lowering.checker.GetReturnTypeOfSignature(lowering.checker.GetSignatureFromDeclaration(function))
	}
	return nil
}

// impliedExpressionTarget asks once per parent expression, even for nil tuple
// element targets. The checker and source tree stay fixed for this lowering;
// branches share the parent's type and array elements share its element type.
func (lowering *lowering) impliedExpressionTarget(parent *ast.Node) *checker.Type {
	if target, ok := lowering.slots.implied[parent]; ok {
		return target
	}
	query := lowering.impliedTargetQuery
	if query == nil {
		query = lowering.checker.GetTypeAtLocation
	}
	target := query(parent)
	if parent.Kind == ast.KindArrayLiteralExpression {
		literal := target
		target = nil
		if lowering.isArrayType(literal) {
			if arguments := lowering.checker.GetTypeArguments(literal); len(arguments) == 1 {
				target = arguments[0]
			}
		}
	}
	if lowering.slots.implied == nil {
		lowering.slots.implied = make(map[*ast.Node]*checker.Type)
	}
	lowering.slots.implied[parent] = target
	return target
}

// slotTargets are the slots a value is judged against that the checker's contextual type doesn't give.
type slotTargets struct {
	// explicit is the slot a caller set for a value the checker gives none to, which slotType returns
	// before the contextual type: a delayed Array write's element, whose parameter lib types any.
	explicit map[*ast.Node]*checker.Type
	// implied memoizes impliedExpressionTarget's answer per parent, within this checker.
	implied map[*ast.Node]*checker.Type
}

// slotType is the slot a value at node goes into: the one a caller set for it (slots.explicit), or the
// one tsc's contextual typing carries down from it to a part of the value (carriedSlot), or else the
// checker's contextual type, exactly. Every refusal rule reads its slot here and never from the checker
// (TestRefusalRulesReadTheirSlotThroughSlotType), so a caller that judges a value against a slot the
// checker doesn't give sets it and runs the whole registry over the value, and no rule is skipped
// because a second list beside the registry forgot it (#b6m00y7).
func (lowering *lowering) slotType(node *ast.Node) *checker.Type {
	if len(lowering.slots.explicit) > 0 {
		if slot, carried, _ := lowering.carriedSlot(node); carried {
			return slot
		}
	}
	return lowering.checker.GetContextualType(node, checker.ContextFlagsNone)
}

// keepSlot sets slot as node's own for the rest of the lowering. refuseInSlot only judges, but lowering
// has checks of its own at a value that read slotType (expression's weak or strong keep, a host object's
// view, a tuple where an array goes), so a value written into a slot the checker doesn't give is lowered
// with that slot kept, as what it's written into, the way a direct write's value is.
func (lowering *lowering) keepSlot(node *ast.Node, slot *checker.Type) {
	if lowering.slots.explicit == nil {
		lowering.slots.explicit = map[*ast.Node]*checker.Type{}
	}
	lowering.slots.explicit[node] = slot
}

// slotSet is whether node's slot comes from one a caller set (carriedSlot). A rule that reads a site's
// slot some other way than the contextual type, such as an argument's parameter from the call's resolved
// signature, reads slotType instead when this holds: a delayed write's call is lib's, whose parameter is
// any, and the slot the caller set is the one the value is written into.
func (lowering *lowering) slotSet(node *ast.Node) bool {
	if len(lowering.slots.explicit) == 0 {
		return false
	}
	_, carried, _ := lowering.carriedSlot(node)
	return carried
}

// carriedSlot is node's slot when it comes from one a caller set: node's own, or the one tsc's
// contextual typing would carry down to it from an enclosing value that has one, through parentheses, a
// non-null, an as const, a conditional's branches, a logical operand, the right of a comma, and a
// literal's property, shorthand, spread or element. carried is false when no explicit slot reaches node,
// and the checker's contextual type is its slot. readable is false when one reaches it but Adamic can't
// read node's part off it (a computed name, a property the slot doesn't declare, an element of a slot
// that isn't an array or a tuple, or a parent kind this doesn't model, such as an await's operand), and
// refuseInSlot fails closed rather than judging node by the checker's. Only the kinds tsc carries
// nothing through are let go (slotIndependent), so a kind nobody listed fails closed (Compiler's must on
// c06ed629).
func (lowering *lowering) carriedSlot(node *ast.Node) (slot *checker.Type, carried bool, readable bool) {
	if slot, set := lowering.slots.explicit[node]; set {
		return slot, true, true
	}
	parent := node.Parent
	if parent == nil {
		return nil, false, false
	}
	switch parent.Kind {
	case ast.KindParenthesizedExpression, ast.KindNonNullExpression:
		return lowering.carriedSlot(parent)
	case ast.KindAsExpression:
		// x as const keeps the slot x goes into; any other assertion gives x the asserted type.
		if as := parent.AsAsExpression(); as.Type.Kind == ast.KindTypeReference &&
			ast.IsIdentifier(as.Type.AsTypeReferenceNode().TypeName) &&
			as.Type.AsTypeReferenceNode().TypeName.Text() == "const" {
			return lowering.carriedSlot(parent)
		}
	case ast.KindConditionalExpression:
		if conditional := parent.AsConditionalExpression(); conditional.WhenTrue == node ||
			conditional.WhenFalse == node {
			return lowering.carriedSlot(parent)
		}
	case ast.KindBinaryExpression:
		binary := parent.AsBinaryExpression()
		switch binary.OperatorToken.Kind {
		case ast.KindBarBarToken, ast.KindQuestionQuestionToken:
			return lowering.carriedSlot(parent)
		case ast.KindAmpersandAmpersandToken, ast.KindCommaToken:
			// Only the right is the value; tsc gives the left no slot.
			if binary.Right == node {
				return lowering.carriedSlot(parent)
			}
			if _, carried, _ := lowering.carriedSlot(parent); carried {
				return nil, true, true
			}
		}
	case ast.KindPropertyAssignment:
		if parent.AsPropertyAssignment().Initializer == node {
			literal, carried, readable := lowering.carriedSlot(parent.Parent)
			if !carried || !readable {
				return nil, carried, readable
			}
			property, readable := lowering.carriedProperty(literal, parent.Name())
			return property, true, readable
		}
	case ast.KindObjectLiteralExpression:
		// A member of the literal: a spread is the literal's whole slot, and a property, a shorthand, a
		// method or an accessor is its property's.
		if node.Kind == ast.KindSpreadAssignment {
			return lowering.carriedSlot(parent)
		}
		if literal, carried, readable := lowering.carriedSlot(parent); carried {
			if !readable {
				return nil, true, false
			}
			property, readable := lowering.carriedProperty(literal, node.Name())
			return property, true, readable
		}
	case ast.KindShorthandPropertyAssignment:
		// { p } is the variable written as the literal's property p.
		if parent.Name() == node {
			literal, carried, readable := lowering.carriedSlot(parent.Parent)
			if !carried || !readable {
				return nil, carried, readable
			}
			property, readable := lowering.carriedProperty(literal, node)
			return property, true, readable
		}
	case ast.KindSpreadAssignment:
		return lowering.carriedSlot(parent.Parent)
	case ast.KindSpreadElement:
		if parent.Parent.Kind == ast.KindArrayLiteralExpression {
			return lowering.carriedSlot(parent.Parent)
		}
	case ast.KindArrayLiteralExpression:
		array, carried, readable := lowering.carriedSlot(parent)
		if !carried || !readable || array == nil {
			return nil, carried, readable
		}
		array = lowering.checker.GetNonNullableType(array)
		elements := parent.AsArrayLiteralExpression().Elements.Nodes
		if checker.IsTupleType(array) {
			index := slices.Index(elements, node)
			arguments := lowering.checker.GetTypeArguments(array)
			if index < 0 || index >= len(arguments) || slices.ContainsFunc(
				elements[:index],
				func(element *ast.Node) bool { return element.Kind == ast.KindSpreadElement },
			) {
				return nil, true, false
			}
			return arguments[index], true, true
		}
		if lowering.isArrayType(array) {
			return lowering.elementTypeOfArray(array), true, true
		}
		return nil, true, false
	}
	if slotIndependent(parent, node) {
		return nil, false, false
	}
	if _, carried, _ := lowering.carriedSlot(parent); carried {
		return nil, true, false
	}
	return nil, false, false
}

// slotIndependent is whether tsc gives node no slot from its parent's, so that whatever slot node has is
// its own: a call's callee and arguments (which take its parameters), an access's object and key, an
// operator's operands but the ones carriedSlot carries, a conditional's test, an assertion's operand
// (the asserted type), an untagged template's spans, a computed key, a property's name, a spread
// argument in a call, and any type. It names the kinds that carry nothing, never the ones that carry,
// so a kind left off it fails closed in carriedSlot.
func slotIndependent(parent, node *ast.Node) bool {
	if ast.IsPartOfTypeNode(node) {
		return true
	}
	switch parent.Kind {
	case ast.KindCallExpression, ast.KindNewExpression, ast.KindTaggedTemplateExpression,
		ast.KindPropertyAccessExpression, ast.KindElementAccessExpression, ast.KindBinaryExpression,
		ast.KindPrefixUnaryExpression, ast.KindPostfixUnaryExpression, ast.KindTypeOfExpression, ast.KindVoidExpression,
		ast.KindDeleteExpression, ast.KindConditionalExpression, ast.KindAsExpression, ast.KindSatisfiesExpression,
		ast.KindTypeAssertionExpression, ast.KindTemplateExpression, ast.KindTemplateSpan, ast.KindComputedPropertyName,
		ast.KindSpreadElement, ast.KindPropertyAssignment, ast.KindShorthandPropertyAssignment:
		return true
	}
	return false
}

// carriedProperty is the slot tsc carries from a literal's slot to its property name: the property's
// declared type, or the slot's string index signature. readable is false for a computed name or one
// the slot doesn't declare, which Adamic can't read off it.
func (lowering *lowering) carriedProperty(literal *checker.Type, name *ast.Node) (*checker.Type, bool) {
	if literal == nil {
		// No slot reaches the literal, so none reaches its property.
		return nil, true
	}
	if name == nil || !ast.IsIdentifier(name) && !ast.IsStringLiteral(name) && !ast.IsNumericLiteral(name) {
		return nil, false
	}
	present := lowering.checker.GetNonNullableType(literal)
	if property := lowering.checker.GetPropertyOfType(present, name.Text()); property != nil {
		return lowering.checker.GetTypeOfSymbol(property), true
	}
	if index := lowering.checker.GetIndexTypeOfType(present, lowering.checker.GetStringType()); index != nil {
		return index, true
	}
	return nil, false
}

// destructuringTarget is the array or object pattern a value is assigned into, [a, b] = value or
// { a, b } = value, or nil.
func destructuringTarget(node *ast.Node) *ast.Node {
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	if parent := outer.Parent; parent != nil && parent.Kind == ast.KindBinaryExpression {
		binary := parent.AsBinaryExpression()
		if binary.OperatorToken.Kind == ast.KindEqualsToken &&
			binary.Right == outer &&
			(binary.Left.Kind == ast.KindArrayLiteralExpression ||
				binary.Left.Kind == ast.KindObjectLiteralExpression) {
			return binary.Left
		}
	}
	return nil
}

// refuseWholeWidening judges a value assigned into a pattern as one value seen as the pattern's
// type, the way any other value at a view site is judged, for a value whose parts the pattern
// doesn't read out one by one. A fresh literal, ({ x: options[name] } = { x: 3 }), keeps
// freshOrWidened's exemption: it's made as the pattern's type and held by nothing else.
func (lowering *lowering) refuseWholeWidening(node *ast.Node, own *checker.Type) error {
	contextual := lowering.slotType(node)
	if contextual == nil {
		return nil
	}
	if found := lowering.freshOrWidened(node, own, contextual); found != nil {
		return lowering.wideningRefusal(node, own, contextual, found)
	}
	return nil
}

// refuseElementWidening refuses [a, b] = tuple when an element is seen through its name's type as
// a view that can write what the element can't hold: [animals] = [dogs] puts a Dog[] in an
// Animal[]. A value that isn't a tuple is judged whole, as anywhere.
func (lowering *lowering) refuseElementWidening(node *ast.Node, pattern *ast.Node) error {
	own := lowering.checker.GetTypeAtLocation(node)
	if !checker.IsTupleType(own) {
		return lowering.refuseWholeWidening(node, own)
	}
	elements := lowering.checker.GetTypeArguments(own)
	for index, target := range pattern.AsArrayLiteralExpression().Elements.Nodes {
		if index >= len(elements) || target.Kind == ast.KindOmittedExpression {
			continue
		}
		to := lowering.checker.GetTypeAtLocation(target)
		if found := lowering.widened(elements[index], to, map[[2]*checker.Type]bool{}); found != nil {
			return &Refused{
				Where: lowering.program.Where(target),
				What: "a value of type " +
					lowering.checker.TypeToString(elements[index]) +
					" seen as " +
					lowering.checker.TypeToString(to) +
					", which can write " +
					lowering.checker.TypeToString(found.target) +
					" where " +
					lowering.checker.TypeToString(found.source) +
					" is read",
				Fix: "make the wider type readonly (readonly T[], ReadonlyMap, readonly fields), which can't write; or copy the value ([...items], { ...item }) (adamic/invariant-mutable)",
			}
		}
	}
	return nil
}

// patternField is one field an object pattern reads out of a value: the value's field, the target
// it's stored into with that target's declared type, and the default stored there when the field
// is undefined, or nil.
type patternField struct {
	source       *checker.Type
	target       *ast.Node
	targetType   *checker.Type
	defaultValue *ast.Node
}

// refuseFieldWidening refuses { a, b: c } = value when a field is seen through its target's type
// as a view that can write what the field can't hold: ({ pets } = kennel()) puts kennel's Dog[] in
// an Animal[]. A default is judged against its target too. A value the pattern can't read field by
// field is judged whole, as anywhere.
func (lowering *lowering) refuseFieldWidening(node *ast.Node, pattern *ast.Node) error {
	own := lowering.checker.GetTypeAtLocation(node)
	fields, readable := lowering.patternFields(own, pattern)
	if !readable {
		return lowering.refuseWholeWidening(node, own)
	}
	for _, field := range fields {
		if found := lowering.widened(field.source, field.targetType, map[[2]*checker.Type]bool{}); found != nil {
			return &Refused{
				Where: lowering.program.Where(field.target),
				What: "a value of type " +
					lowering.checker.TypeToString(field.source) +
					" seen as " +
					lowering.checker.TypeToString(field.targetType) +
					", which can write " +
					lowering.checker.TypeToString(found.target) +
					" where " +
					lowering.checker.TypeToString(found.source) +
					" is read",
				Fix: "make the wider type readonly (readonly T[], ReadonlyMap, readonly fields), which can't write; or copy the value ([...items], { ...item }) (adamic/invariant-mutable)",
			}
		}
		if field.defaultValue == nil {
			continue
		}
		fallback := lowering.checker.GetTypeAtLocation(field.defaultValue)
		if found := lowering.widened(fallback, field.targetType, map[[2]*checker.Type]bool{}); found != nil {
			return &Refused{
				Where: lowering.program.Where(field.defaultValue),
				What: "a value of type " +
					lowering.checker.TypeToString(fallback) +
					" seen as " +
					lowering.checker.TypeToString(field.targetType) +
					", which can write " +
					lowering.checker.TypeToString(found.target) +
					" where " +
					lowering.checker.TypeToString(found.source) +
					" is read",
				Fix: "make the wider type readonly (readonly T[], ReadonlyMap, readonly fields), which can't write; or copy the value ([...items], { ...item }) (adamic/invariant-mutable)",
			}
		}
	}
	return nil
}

// patternFields lists the fields an object pattern reads out of a value of type own, each by a
// name own declares. readable is false where the pattern can't be read field by field: own is a
// union or an intersection, an element is a rest or has a computed key, a target is a nested
// pattern, an element access or carries its own default ({ a: b = 1 }), or own doesn't declare
// the name.
func (lowering *lowering) patternFields(own *checker.Type, pattern *ast.Node) (fields []patternField, readable bool) {
	if own.Flags()&checker.TypeFlagsUnionOrIntersection != 0 {
		return nil, false
	}
	for _, property := range pattern.AsObjectLiteralExpression().Properties.Nodes {
		var field patternField
		switch property.Kind {
		case ast.KindShorthandPropertyAssignment:
			// { a } and { a = 1 }: the field goes into the variable a names.
			symbol := lowering.checker.GetShorthandAssignmentValueSymbol(property)
			if symbol == nil {
				return nil, false
			}
			field.target = property.Name()
			field.targetType = lowering.checker.GetTypeOfSymbol(symbol)
			field.defaultValue = property.AsShorthandPropertyAssignment().ObjectAssignmentInitializer
		case ast.KindPropertyAssignment:
			// { a: b } and { a: this.b }: an assignment target's type is its declared type.
			initializer := property.AsPropertyAssignment().Initializer
			if !ast.IsIdentifier(initializer) && !ast.IsPropertyAccessExpression(initializer) {
				return nil, false
			}
			field.target = initializer
			field.targetType = lowering.checker.GetTypeAtLocation(initializer)
		default:
			return nil, false
		}
		name := property.Name()
		if name == nil || !ast.IsIdentifier(name) && !ast.IsStringLiteral(name) && !ast.IsNumericLiteral(name) {
			return nil, false
		}
		symbol := lowering.checker.GetPropertyOfType(own, name.Text())
		if symbol == nil || field.targetType == nil {
			return nil, false
		}
		field.source = lowering.checker.GetTypeOfSymbol(symbol)
		fields = append(fields, field)
	}
	return fields, true
}

// genericFunction reports whether an expression is a function with type parameters of its own,
// which tsc instantiates to the type it's written into rather than viewing it through that type.
func (lowering *lowering) genericFunction(node *ast.Node) bool {
	for _, signature := range lowering.checker.GetSignaturesOfType(
		lowering.checker.GetTypeAtLocation(node),
		checker.SignatureKindCall,
	) {
		if len(signature.TypeParameters()) > 0 {
			return true
		}
	}
	return false
}
