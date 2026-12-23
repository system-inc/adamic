package lower

import (
	"slices"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// viewSite reports whether an expression is a value going into a typed slot: an initializer (a
// variable's, a parameter's default, a class field's), the right of an assignment (=, ??=, ||= or &&=),
// an argument, a returned value, a literal's property (shorthand too) or element, or an arrow's
// expression body.
// Parentheses around it are the same site.
func viewSite(node *ast.Node) bool {
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	parent := outer.Parent
	if parent == nil {
		return false
	}
	switch parent.Kind {
	case ast.KindVariableDeclaration:
		// A destructuring declaration without a type keeps nothing of the value: its names take the
		// types of its parts, and the pattern's own type (its fields any) is no view of it.
		declaration := parent.AsVariableDeclaration()
		if ast.IsBindingPattern(declaration.Name()) && declaration.Type == nil {
			return false
		}
		return declaration.Initializer == outer
	case ast.KindBinaryExpression:
		// ??=, ||= and &&= store their right into the left's slot as = does, so the right of each is a
		// view site too. Taking only = let a Dog[] into an Animal[] by ??= and a readonly field become
		// writable by ??=, both lowered wrong (#6jq01hc).
		binary := parent.AsBinaryExpression()
		return (binary.OperatorToken.Kind == ast.KindEqualsToken || logicalAssignment(binary.OperatorToken.Kind)) &&
			binary.Right == outer
	case ast.KindCallExpression:
		return parent.AsCallExpression().Expression != outer
	case ast.KindNewExpression:
		return parent.AsNewExpression().Expression != outer
	case ast.KindReturnStatement, ast.KindArrayLiteralExpression:
		return true
	case ast.KindPropertyAssignment:
		return parent.AsPropertyAssignment().Initializer == outer
	case ast.KindParameter:
		return parent.AsParameterDeclaration().Initializer == outer
	case ast.KindPropertyDeclaration:
		return parent.AsPropertyDeclaration().Initializer == outer
	case ast.KindArrowFunction:
		return parent.AsArrowFunction().Body == outer
	}
	return false
}

// judgedLiteralMembers are the kinds of an object literal's member refuseWidening judges against the slot
// its property goes into: a property, by its initializer; a shorthand, a spread, a getter, a setter and a
// method, each in its own case. A member of any other kind, one the language adds later, is the value of a
// property nothing judges, so it falls to unjudgedLiteralMember and fails closed (#wjqtypf): a list of the
// kinds that are judged, never of the ones that aren't, so a kind nobody listed can't lower unjudged.
var judgedLiteralMembers = map[ast.Kind]bool{
	ast.KindPropertyAssignment:          true,
	ast.KindShorthandPropertyAssignment: true,
	ast.KindSpreadAssignment:            true,
	ast.KindGetAccessor:                 true,
	ast.KindSetAccessor:                 true,
	ast.KindMethodDeclaration:           true,
}

// refuseWidening refuses a value seen through a type that can write what it can't hold.
func (lowering *lowering) refuseWidening(node *ast.Node) error {
	return lowering.refuseWideningAt(node, false)
}

func (lowering *lowering) refuseWideningAt(node *ast.Node, beforeRelationViews bool) error {
	if lowering.nodeFsFileReadOnlyArgument(node) || lowering.regexCallbackIntrinsicView(node) {
		return nil
	}
	if literalMember(node) && !judgedLiteralMembers[node.Kind] {
		return lowering.unjudgedLiteralMember(node)
	}
	var own *checker.Type
	var contextual *checker.Type
	var found *widening
	switch {
	case node.Kind == ast.KindAsExpression:
		as := node.AsAsExpression()
		if as.Type.Kind == ast.KindTypeReference &&
			ast.IsIdentifier(as.Type.AsTypeReferenceNode().TypeName) &&
			as.Type.AsTypeReferenceNode().TypeName.Text() == "const" {
			return nil
		}
		source, target := lowering.checker.GetTypeAtLocation(as.Expression), lowering.checker.GetTypeAtLocation(node)
		if lowering.checker.IsTypeAssignableTo(source, target) ||
			lowering.checker.IsTypeAssignableTo(lowering.checker.GetWidenedType(source), target) {
			if provenRelationError := lowering.provenRelation(node, as.Expression, target); provenRelationError != nil {
				allClasses := true
				for _, member := range slices.Concat(
					castMembers(lowering.concrete(source)),
					castMembers(lowering.concrete(target)),
				) {
					allClasses = allClasses && isClassInstance(member)
				}
				if allClasses ||
					!lowering.checkedAssertionSource(node) ||
					!lowering.optionalOnlyRelationFailure(as.Expression, target) {
					return provenRelationError
				}
				if !beforeRelationViews {
					if requireOptionalCastViewError := lowering.requireOptionalCastView(
						node,
						as.Expression,
						source,
						target,
						lowering.concrete(target),
					); requireOptionalCastViewError != nil {
						return requireOptionalCastViewError
					}
				}
			}
		} else {
			// Preserve the existing checks on downcasts; their lowering belongs to cast.go.
			own, contextual = source, target
			if found = lowering.freshOrWidened(as.Expression, own, contextual); found != nil {
				break
			}
		}
		own, contextual, found = lowering.castSlotWidened(node)
	case node.Kind == ast.KindSatisfiesExpression:
		satisfies := node.AsSatisfiesExpression()
		if provenRelationError := lowering.provenRelation(
			node,
			satisfies.Expression,
			lowering.checker.GetTypeAtLocation(satisfies.Type),
		); provenRelationError != nil {
			return provenRelationError
		}
		own, contextual, found = lowering.castSlotWidened(node)
	case node.Kind == ast.KindShorthandPropertyAssignment:
		// { pets } is { pets: pets }: the variable seen as the literal's property, judged exactly as the
		// named form's initializer is, against the slot its name has (slotType). Reading the property off
		// the literal's slot instead missed it whenever that slot was a union holding undefined, such as a
		// return type `{ p: W } | undefined`: undefined has no p, so the union had none, and a readonly R
		// went out as a writable W unjudged (#20nf0sm). The name's slot is the checker's contextual type
		// for the property, or carriedSlot's, both of which look past undefined. Where the checker names no
		// slot for the name but the literal has one, the property of each member the literal can sit in is
		// judged instead, so a slot the checker can't name never lets the value through unjudged
		// (literalMemberSlots). A shorthand's key is its name, which is always read.
		slots, key, _ := lowering.literalMemberSlots(node)
		own = lowering.checker.GetTypeAtLocation(node.Name())
		contextual, found = lowering.literalMemberWidened(node, node.Name(), own, slots, key)
	case node.Kind == ast.KindGetAccessor && literalMember(node):
		// { get p(): R { return r; } } is r seen as the literal's property p, judged exactly as { p: r } is:
		// each value the getter returns against each slot of p. Nothing judged it before #wjqtypf, since a
		// getter isn't an expression, so a readonly R went out as a writable W. Each return statement's
		// value is judged at its own site, not the getter's declared type, so a literal made right there
		// keeps its freshness (freshOrWidened): `get p(): { readonly t: number } { return { t: 1 }; }` is a
		// new object at every read, which no other name holds. A getter judges what the property reads as; a
		// setter beside it is judged in its own case, by what it takes.
		slots, key, readable := lowering.literalMemberSlots(node)
		if !readable {
			return lowering.unreadableLiteralMember(node, "a getter")
		}
		for _, returned := range returnedExpressions(node) {
			own = lowering.checker.GetTypeAtLocation(returned)
			if contextual, found = lowering.literalMemberWidened(node, returned, own, slots, key); found != nil {
				break
			}
		}
	case node.Kind == ast.KindSetAccessor && literalMember(node):
		return lowering.literalSetterRefusal(node)
	case node.Kind == ast.KindMethodDeclaration && literalMember(node):
		// { get(): R { return r; } } is a function seen as the literal's property, judged in
		// literalMethodRefusal (#wjqtypf).
		slots, _, readable := lowering.literalMemberSlots(node)
		if !readable {
			return lowering.unreadableLiteralMember(node, "a method")
		}
		return lowering.literalMethodRefusal(node, slots)
	case node.Kind == ast.KindSpreadAssignment:
		// { ...kennel } copies kennel's fields, not what they hold: each field not written again after
		// it is kennel's value seen as the literal's field. It's judged against each member of the
		// literal's slot the literal can sit in, since a union's own properties are only those every
		// member has, and `{ p: W } | undefined` has none (#20nf0sm, Lower's neighbor).
		literal := lowering.slotType(node.Parent)
		if literal == nil {
			return nil
		}
		skip := lowering.literalKeysAfter(node)
		own = lowering.checker.GetTypeAtLocation(node.AsSpreadAssignment().Expression)
		for _, member := range lowering.literalSlotMembers(node.Parent, literal) {
			contextual = member
			if lowering.declaredKeys {
				// A copy writes each of the spread's entries under its key, so a dictionary's can land
				// under the literal's declared properties; its own declared properties are only copied.
				found = lowering.declaredKeyWidened(own, member, skip, true)
			}
			if found == nil {
				found = lowering.widenedProperties(own, member, skip, nil, true, map[[2]*checker.Type]bool{})
			}
			if found != nil {
				break
			}
		}
	default:
		if node.Kind == ast.KindParenthesizedExpression || !lowering.isExpression(node) {
			return nil
		}
		if lowering.genericFunction(node) {
			// same<Item> written where a (value: number) => number goes is instantiated to exactly
			// that type, Item = number, so there's no wider view of it to judge.
			return nil
		}
		if pattern := destructuringTarget(node); pattern != nil {
			// [a, b] = tuple and { a, b } = value keep nothing of the pattern: each element or field
			// is read out and stored into its target, so each is the view, seen as its target's type,
			// and the pattern isn't one.
			if pattern.Kind == ast.KindObjectLiteralExpression {
				return lowering.refuseFieldWidening(node, pattern)
			}
			return lowering.refuseElementWidening(node, pattern)
		}
		if viewSite(node) {
			contextual = lowering.slotType(node)
		}
		read := false
		if contextual == nil && !lowering.conditionalBranchInSlot(node) {
			// An operand of ||, ?? or ?: is judged where its expression lands (operandLanding): against a
			// declared slot's type, or as a read where nothing holds it.
			contextual, read = lowering.operandLanding(node)
			if contextual == nil {
				// With no type written for it, a value can still be taken into a wider one tsc made: the
				// union of a conditional's branches reduced to the wider (flag ? dogs : animals is an
				// Animal[]), a literal's elements likewise, a function's returns likewise.
				contextual = lowering.impliedTarget(node)
			}
		}
		if contextual == nil {
			return nil
		}
		own = lowering.checker.GetTypeAtLocation(node)
		if andLeftOperand(node) {
			// Only the left's falsy arms reach an &&'s result: one that can only be an object never does.
			if own = lowering.falsyArms(own); own == nil {
				return nil
			}
		}
		if read {
			found = lowering.readWidened(node, own, contextual)
		} else {
			found = lowering.freshOrWidened(node, own, contextual)
		}
		if found == nil &&
			node.Parent != nil &&
			node.Parent.Kind == ast.KindPropertyAssignment &&
			node.Parent.AsPropertyAssignment().Initializer == node {
			if name := node.Parent.Name(); name != nil &&
				(ast.IsIdentifier(name) || ast.IsStringLiteral(name) || ast.IsNumericLiteral(name)) {
				if literal := lowering.slotType(node.Parent.Parent); literal != nil {
					contextual, found = lowering.memberLiteralSlotWidened(
						node,
						node.Parent.Parent,
						own,
						literal,
						name.Text(),
						contextual,
					)
				}
			}
		}
	}
	if found == nil {
		return nil
	}
	return lowering.wideningRefusal(node, own, contextual, found)
}

// literalSlotMembers is each member of an object literal's slot the literal is judged against: the slot
// itself when it isn't a union, and otherwise every member that isn't a primitive (undefined and null
// among them) and that the literal's own type is assignable to, since a member it isn't assignable to
// never holds it. That filter only narrows which members are judged, and it's no relation of its own:
// tsc lets a literal into a discriminated union it fits as a whole but fits no one member of, by
// splitting its discriminant (`{ ...h, k }` with k: 'x' | 'y', into `{ k: 'x'; p: W } | { k: 'y'; p: W }`),
// so when no member passes the filter, every non-primitive member is judged, and the list is never empty
// while the slot has an object member (#20nf0sm, Compiler's road on d2a29ebf).
func (lowering *lowering) literalSlotMembers(literal *ast.Node, slot *checker.Type) []*checker.Type {
	if slot.Flags()&checker.TypeFlagsUnion == 0 {
		return []*checker.Type{slot}
	}
	own := lowering.checker.GetTypeAtLocation(literal)
	var members []*checker.Type
	var objects []*checker.Type
	for _, member := range slot.Types() {
		if member.Flags()&checker.TypeFlagsPrimitive != 0 {
			continue
		}
		objects = append(objects, member)
		if lowering.checker.IsTypeAssignableTo(own, member) {
			members = append(members, member)
		}
	}
	if len(members) == 0 {
		return objects
	}
	return members
}

// literalMember is whether node is a member of an object literal.
func literalMember(node *ast.Node) bool {
	return node.Parent != nil && node.Parent.Kind == ast.KindObjectLiteralExpression
}

// unjudgedLiteralMember is not yet for a member of an object literal whose kind refuseWidening doesn't judge
// (judgedLiteralMembers), wherever a slot names its property: its value would go into that slot unjudged.
// Where no slot names it, nothing sees it as anything, and it's let through, as is one whose key can't be
// read into a slot with an index signature (literalSlotIndexed).
func (lowering *lowering) unjudgedLiteralMember(member *ast.Node) error {
	slots, _, readable := lowering.literalMemberSlots(member)
	if readable && len(slots) == 0 || !readable && lowering.literalSlotIndexed(member) {
		return nil
	}
	return lowering.notYet(member, describe(member)+
		" in an object literal written where a slot names its property, which stage 0 judges for a property, a shorthand, a spread, a getter, a setter and a method only")
}

// literalSetterRefusal judges a setter in an object literal against each slot of its property. A writer
// through the slot can set anything the slot's type holds, so the setter must take all of it, and what it
// takes must not be seen as a type that can write what it can't hold. tsc relates only what the property
// reads as, the getter's type, so `{ get p(): Dog, set p(v: Dog) }` was accepted as `{ p: Animal }` and
// handed a Cat; a getter beside the setter judges the reads, never this road (#wjqtypf, Compiler's must on
// 0ee9e50b). A setter with no getter beside it is not yet wherever a slot names its property, since the
// property then reads as undefined where the slot says it holds the slot's type.
func (lowering *lowering) literalSetterRefusal(member *ast.Node) error {
	slots, key, readable := lowering.literalMemberSlots(member)
	if !readable {
		return lowering.unreadableLiteralMember(member, "a setter")
	}
	if len(slots) == 0 {
		return nil
	}
	parameters := lowering.checker.GetSignatureFromDeclaration(member).Parameters()
	if len(parameters) != 1 {
		return lowering.notYet(member, "a setter in an object literal without exactly one parameter")
	}
	takes := lowering.checker.GetTypeOfSymbol(parameters[0])
	for _, slot := range slots {
		if !lowering.enumAssignable(slot, takes) ||
			!lowering.checker.IsTypeAssignableTo(slot, takes) ||
			lowering.writeHidesField(slot, takes) {
			return &Refused{
				Where: lowering.program.Where(member),
				What: "a setter of " +
					key +
					" taking " +
					lowering.checker.TypeToString(takes) +
					" seen as the property " +
					key +
					": " +
					lowering.checker.TypeToString(slot) +
					", so a write through it can hand the setter what it can't take",
				Fix: "take " +
					lowering.checker.TypeToString(slot) +
					" in the setter, or make " +
					key +
					" readonly in the type it's seen as, which can't write (adamic/invariant-mutable)",
			}
		}
		if found := lowering.widened(slot, takes, map[[2]*checker.Type]bool{}); found != nil {
			return lowering.wideningRefusal(member, slot, takes, found)
		}
	}
	for _, sibling := range member.Parent.AsObjectLiteralExpression().Properties.Nodes {
		if sibling.Kind != ast.KindGetAccessor {
			continue
		}
		if siblingKey, siblingReadable := lowering.literalMemberKey(sibling); siblingReadable && siblingKey == key {
			return nil
		}
	}
	return lowering.notYet(
		member,
		"a setter with no getter in an object literal written where a slot names its property, which reads as "+
			"undefined where the slot says it holds "+
			lowering.checker.TypeToString(slots[0]),
	)
}

// literalMethodRefusal judges a method in an object literal against each slot of its property, as a
// function seen as the slot's: its parameters both ways, as widened's signatures branch relates them
// (widenedParameters), and each value it returns against the slot's result at its own return statement,
// not the method's declared result, so a literal made right there keeps its freshness (freshOrWidened):
// `next() { return { value: 1, done: false }; }` seen as returning `{ value: number; done: boolean }` is
// a new object every call, which nothing else holds. A method with type parameters of its own gives up
// that freedom: its return statements are typed by them, which widened passes when unconstrained, so
// `{ get<T>(x: T): T { return x; } }` seen as `{ get(x: R): W }` would let R out as W. Its declared result,
// as the slot instantiates it (T := R), is judged instead, which fails closed (Lower's must on 29bc3e33).
// widened relates a function to one non-generic signature only, so a slot with type parameters
// (PromiseLike's then<TResult1, TResult2>) or overloads is not yet, never refused by a relation that
// doesn't hold, for any method. That not yet is l.unlowerable, returned only once every module has lowered
// (lower.go), so any other stop is the one a program hears: a literal thenable's own stops ("return of
// thenables") are raised in moduleStatements, after refuse, where refusal.deferred, refuse's lowest stop,
// would still have come first. It fails closed, since the program stops on it when nothing else does. An
// async or generator method's return statements don't give what it returns, a promise or an iterator does,
// so it's judged whole by widened. A slot with no call signature calls nothing through it, and judges
// nothing here (#wjqtypf).
func (lowering *lowering) literalMethodRefusal(method *ast.Node, slots []*checker.Type) error {
	own := lowering.checker.GetTypeAtLocation(method)
	whole := generatorDeclaration(method) || ast.HasSyntacticModifier(method, ast.ModifierFlagsAsync)
	signature := lowering.checker.GetSignatureFromDeclaration(method)
	for _, slot := range slots {
		for _, member := range lowering.methodSlotMembers(own, slot) {
			slotSignatures := lowering.checker.GetSignaturesOfType(member, checker.SignatureKindCall)
			if len(slotSignatures) == 0 {
				continue
			}
			if len(slotSignatures) > 1 {
				lowering.holdUnlowerable(lowering.notYet(
					method,
					"a method in an object literal seen as an overloaded method, which stage 0 doesn't judge",
				))
				return nil
			}
			if len(slotSignatures[0].TypeParameters()) > 0 {
				lowering.holdUnlowerable(lowering.notYet(
					method,
					"a method in an object literal seen as a generic method, which stage 0 doesn't judge",
				))
				return nil
			}
			if whole {
				if found := lowering.widened(own, member, map[[2]*checker.Type]bool{}); found != nil {
					return lowering.wideningRefusal(method, own, member, found)
				}
				continue
			}
			if lowering.censusDiscardedMarkerPredicate(signature, slotSignatures[0]) {
				continue
			}
			judged := signature
			if len(judged.TypeParameters()) > 0 {
				judged = instantiateSignatureInContextOf(lowering.checker, judged, slotSignatures[0], nil, nil)
			}
			result := lowering.checker.GetReturnTypeOfSignature(slotSignatures[0])
			if lowering.censusNeverRestSignature(slotSignatures[0]) {
				// Handed nothing it can take, so only what it returns is a view (widened's census branch).
				if source := lowering.checker.GetReturnTypeOfSignature(
					judged,
				); !lowering.checker.IsTypeAssignableTo(source, result) {
					return lowering.wideningRefusal(method, own, member, &widening{source: source, target: result})
				}
			} else if found := lowering.widenedParameters(
				judged,
				slotSignatures[0],
				map[[2]*checker.Type]bool{},
			); found != nil {
				return lowering.wideningRefusal(method, own, member, found)
			}
			if len(signature.TypeParameters()) > 0 {
				// Its own type parameters type its return statements, and widened passes an unconstrained
				// one, so its result as the slot instantiates it is judged instead.
				if found := lowering.widened(
					lowering.checker.GetReturnTypeOfSignature(judged),
					result,
					map[[2]*checker.Type]bool{},
				); found != nil {
					return lowering.wideningRefusal(method, own, member, found)
				}
				continue
			}
			for _, returned := range returnedExpressions(method) {
				if found := lowering.freshOrWidened(
					returned,
					lowering.checker.GetTypeAtLocation(returned),
					result,
				); found != nil {
					return lowering.wideningRefusal(method, own, member, found)
				}
			}
		}
	}
	return nil
}

// methodSlotMembers is each member of a method's slot it's judged against: the slot itself when it isn't a
// union of several, and otherwise every member the method's type is assignable to, as widened sees a value
// seen as a union. That filter only narrows which members are judged, so when none passes, every member
// with a call signature is judged, and the list is never empty while one has one (literalSlotMembers'
// fix, #20nf0sm, Lower's must on b3e90772).
func (lowering *lowering) methodSlotMembers(own *checker.Type, slot *checker.Type) []*checker.Type {
	members := lowering.definedMembers(slot)
	if len(members) <= 1 {
		return members
	}
	var assignable []*checker.Type
	var callable []*checker.Type
	for _, member := range members {
		if len(lowering.checker.GetSignaturesOfType(member, checker.SignatureKindCall)) > 0 {
			callable = append(callable, member)
		}
		if lowering.checker.IsTypeAssignableTo(own, member) {
			assignable = append(assignable, member)
		}
	}
	if len(assignable) == 0 {
		return callable
	}
	return assignable
}

// returnedExpressions is each value a function's own return statements give back, and none of a function
// or class nested in it, whose returns are its own.
func returnedExpressions(function *ast.Node) []*ast.Node {
	var returned []*ast.Node
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if ast.IsFunctionLike(node) || ast.IsClassLike(node) {
			return false
		}
		if node.Kind == ast.KindReturnStatement {
			if expression := node.AsReturnStatement().Expression; expression != nil {
				returned = append(returned, expression)
			}
		}
		node.ForEachChild(visit)
		return false
	}
	if body := function.Body(); body != nil {
		body.ForEachChild(visit)
	}
	return returned
}

// siteResults is each value a function gives back: an arrow's expression body, or each value its own
// return statements give (returnedExpressions).
func siteResults(function *ast.Node) []*ast.Node {
	if body := function.Body(); function.Kind == ast.KindArrowFunction && body != nil && body.Kind != ast.KindBlock {
		return []*ast.Node{body}
	}
	return returnedExpressions(function)
}

// freshFunctionWidened judges a function value written at a view site, when it's fresh for what each call
// returns (freshFunction), against each member of its slot as literalMethodRefusal judges a literal's
// method: its parameters both ways (widenedParameters), and each value it returns as made at the site
// against the slot's result (madeAtSiteWidened), never by the function's inferred result, whose own slots
// no other name sees. A slot member that's overloaded, generic or a census never-rest signature isn't
// related here, so judged is false and the whole value takes widened's path, as a function that isn't fresh
// does. A member with no call signature calls nothing through it, but can still see the function's own
// properties (a Function's readonly name, seen as a writable one), so widened walks it as it did before
// (#k8ed1f2, Adamic's ruling).
func (lowering *lowering) freshFunctionWidened(
	function *ast.Node,
	own *checker.Type,
	contextual *checker.Type,
) (*widening, bool) {
	if !lowering.freshFunction(function) {
		return nil, false
	}
	signature := lowering.checker.GetSignatureFromDeclaration(function)
	visited := map[[2]*checker.Type]bool{}
	for _, member := range lowering.methodSlotMembers(own, contextual) {
		slotSignatures := lowering.checker.GetSignaturesOfType(member, checker.SignatureKindCall)
		if len(slotSignatures) == 0 {
			if found := lowering.widened(own, member, visited); found != nil {
				return found, true
			}
			continue
		}
		if len(slotSignatures) > 1 ||
			len(slotSignatures[0].TypeParameters()) > 0 ||
			lowering.censusNeverRestSignature(slotSignatures[0]) {
			return nil, false
		}
		if found := lowering.widenedParameters(signature, slotSignatures[0], visited); found != nil {
			return found, true
		}
		result := lowering.checker.GetReturnTypeOfSignature(slotSignatures[0])
		for _, returned := range siteResults(function) {
			if found := lowering.madeAtSiteWidened(returned, result, visited); found != nil {
				return found, true
			}
		}
	}
	return nil, true
}

// freshFunction reports whether a function written at a view site, an arrow or a function expression, is
// fresh for what each call returns, #wjqtypf's per-call freshness of a literal's own method carried to a
// function value. Each of its three conditions is read in the function's own body, never across a call
// (#k8ed1f2, Adamic's ruling):
//   - Every value it returns is made right there (madeAtSite). A return with no value, or falling off the
//     end, gives undefined, which holds nothing.
//   - It stores that value nowhere. A value built in the return expression itself can't be named by any
//     statement before the return, and nothing after it, a finally, can name it either. The one way it can
//     still get out is through its own members: a method, an accessor or a function expression in the
//     returned literal is handed the literal as this when it's called, and can push it anywhere, under a
//     type of its own (lendsItself).
//   - The function has no handle but the slot: it's the expression judged at the site, so it's new and only
//     the slot holds it, and a function expression doesn't mention its own name, by which it could call or
//     store itself (namesItself). An async function or a generator gives a promise or an iterator, not what
//     its return statements give, so it's judged whole by its type, as is one with type parameters of its
//     own, whose returns its own parameters type.
func (lowering *lowering) freshFunction(function *ast.Node) bool {
	if function.Kind != ast.KindArrowFunction && function.Kind != ast.KindFunctionExpression {
		return false
	}
	if generatorDeclaration(function) ||
		ast.HasSyntacticModifier(function, ast.ModifierFlagsAsync) ||
		len(lowering.checker.GetSignatureFromDeclaration(function).TypeParameters()) > 0 {
		return false
	}
	if function.Kind == ast.KindFunctionExpression && namesItself(function) {
		return false
	}
	for _, returned := range siteResults(function) {
		if !lowering.madeAtSite(returned) {
			return false
		}
		if lendsItself(returned) {
			return false
		}
	}
	return true
}

// madeAtSite reports whether a value a function returns is made right where it's returned, so no statement
// before the return can name it: an object or an array literal, a new Map, Set or Array or a native copy
// (freshValue), or a conditional whose branches both are, through parentheses. A call, a name, a parameter
// and a property read are not, nor are ||, ??, && and =, since each can give back what something else holds
// (#k8ed1f2, Adamic's ruling).
func (lowering *lowering) madeAtSite(value *ast.Node) bool {
	bare := ast.SkipParentheses(value)
	switch bare.Kind {
	case ast.KindObjectLiteralExpression, ast.KindArrayLiteralExpression:
		return true
	case ast.KindConditionalExpression:
		conditional := bare.AsConditionalExpression()
		return lowering.madeAtSite(conditional.WhenTrue) && lowering.madeAtSite(conditional.WhenFalse)
	case ast.KindNewExpression, ast.KindCallExpression:
		return lowering.freshValue(bare)
	}
	return false
}

// lendsItself reports whether an object literal a function returns, at any branch of a conditional, can
// hand itself to something else when it's called: it has a method, a getter or a setter, or a this inside
// a function in it that isn't an arrow, any of which is given the literal as this and can store it where
// the slot never sees (#k8ed1f2, Adamic's ruling).
func lendsItself(value *ast.Node) bool {
	bare := ast.SkipParentheses(value)
	switch bare.Kind {
	case ast.KindConditionalExpression:
		conditional := bare.AsConditionalExpression()
		return lendsItself(conditional.WhenTrue) || lendsItself(conditional.WhenFalse)
	case ast.KindObjectLiteralExpression:
		for _, member := range bare.AsObjectLiteralExpression().Properties.Nodes {
			switch member.Kind {
			case ast.KindMethodDeclaration, ast.KindGetAccessor, ast.KindSetAccessor:
				return true
			}
		}
		return receivesThis(bare, false)
	}
	return false
}

// freshObjectLiteral reports whether the literal's own slots can be built solely as its contextual
// type. A member that isn't an arrow (a method, a getter or a setter, or a property holding a function
// expression) is given the object as this, and can store it or read it at that type while a wider view
// writes its fields. A member whose this is the literal's own type keeps it fresh: the literal's
// contextual type, or its own type with or without its freshness. A narrower this, declared as a
// parameter (#69vkn0j) or given by a contextual ThisType (#n7mgy3s), doesn't, and nor does a this the
// checker types any other way, since it can't be shown to be the literal's own. A property's function
// expression is read through every outer expression, parentheses, satisfies, as, <T> and ! alike
// (#rj9wg3b): each leaves the function and its this as written.
func (lowering *lowering) freshObjectLiteral(literal *ast.Node) bool {
	for _, member := range literal.AsObjectLiteralExpression().Properties.Nodes {
		switch member.Kind {
		case ast.KindMethodDeclaration, ast.KindGetAccessor, ast.KindSetAccessor:
		case ast.KindPropertyAssignment:
			member = ast.SkipOuterExpressions(member.AsPropertyAssignment().Initializer, ast.OEKAll)
			if member.Kind != ast.KindFunctionExpression {
				continue
			}
		default:
			continue
		}
		if ast.GetThisParameter(member) != nil {
			return false
		}
		if keyword := boundThis(
			member,
		); keyword != nil && !lowering.literalOwnThis(literal, lowering.checker.GetTypeAtLocation(keyword)) {
			return false
		}
	}
	return true
}

// literalOwnThis reports whether given, the type a member of literal is given as this, is the literal's own:
// the literal's slot (slotType), or the literal's own type, fresh or regular. Only
// identity counts, so a ThisType's narrower view, a union, or a type tsc made anew is never the literal's.
func (lowering *lowering) literalOwnThis(literal *ast.Node, given *checker.Type) bool {
	if given == lowering.slotType(literal) {
		return true
	}
	own := lowering.checker.GetTypeAtLocation(literal)
	return given == own || given == regularTypeOfObjectLiteral(lowering.checker, own)
}

// boundThis is the first this keyword in a literal's member that the member itself binds, or nil: not one
// in its name, nor one inside a function under it that isn't an arrow, or a class, either of which binds
// its own (receivesThis).
func boundThis(member *ast.Node) *ast.Node {
	var found *ast.Node
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindThisKeyword {
			found = node
			return true
		}
		if (ast.IsFunctionLike(node) && node.Kind != ast.KindArrowFunction) || ast.IsClassLike(node) {
			return false
		}
		return node.ForEachChild(visit)
	}
	name := member.Name()
	member.ForEachChild(func(child *ast.Node) bool {
		return child != name && visit(child)
	})
	return found
}

// receivesThis reports whether a this keyword under node sits inside a function that isn't an arrow, or a
// class, either of which binds this to what it's called on. bound is whether node is already inside one.
func receivesThis(node *ast.Node, bound bool) bool {
	if node.Kind == ast.KindThisKeyword && bound {
		return true
	}
	binds := bound || (ast.IsFunctionLike(node) && node.Kind != ast.KindArrowFunction) || ast.IsClassLike(node)
	return node.ForEachChild(func(child *ast.Node) bool { return receivesThis(child, binds) })
}

// namesItself reports whether a function expression with a name of its own mentions that name in its
// parameters or its body, by which it could call itself or store itself. A name that only shadows it
// counts too, which can only keep a function from being fresh (#k8ed1f2, Adamic's ruling).
func namesItself(function *ast.Node) bool {
	name := function.Name()
	if name == nil {
		return false
	}
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node == name {
			return false
		}
		if ast.IsIdentifier(node) && node.Text() == name.Text() {
			return true
		}
		return node.ForEachChild(visit)
	}
	return function.ForEachChild(visit)
}

// unreadableLiteralMember is a getter's, a setter's or a method's stop when literalMemberKey can't read its
// key ([key]() {}). Into a slot with an index signature it's a keyed entry of the literal, the write its
// direct twin `handlers[key] = value` makes, which the registry's dictionary and declared-key rules judge,
// so it's let through to them rather than stopped first by a rule that can't read it (#wjqtypf, w10).
// Anywhere else it's not yet.
func (lowering *lowering) unreadableLiteralMember(member *ast.Node, what string) error {
	if lowering.literalSlotIndexed(member) {
		return nil
	}
	return lowering.notYet(member, what+
		" in an object literal whose key can't be read off the literal's slot, where it would be judged against its property")
}

// literalSlotIndexed is whether a member of an object literal goes into a slot with a string or a number
// index signature, in any member of it the literal can sit in (literalSlotMembers).
func (lowering *lowering) literalSlotIndexed(member *ast.Node) bool {
	literal := lowering.slotType(member.Parent)
	if literal == nil {
		return false
	}
	for _, slotMember := range lowering.literalSlotMembers(member.Parent, literal) {
		if lowering.checker.GetIndexTypeOfType(slotMember, lowering.checker.GetStringType()) != nil ||
			lowering.checker.GetIndexTypeOfType(slotMember, lowering.checker.GetNumberType()) != nil {
			return true
		}
	}
	return false
}

// literalMemberSlots is each slot a member of an object literal goes into, with the key it's read under
// (literalMemberKey): its name's own slot (slotType), or, where the checker names none for the name but the
// literal has a slot, the key's property in each member of that slot the literal can sit in
// (literalSlotMembers), so a slot the checker can't name never lets the member through unjudged (#20nf0sm). A
// getter's or a method's name is a declaration's, never an expression the checker gives a slot, so theirs
// are always read off the literal's (#wjqtypf). readable is false when the literal has a slot but the key
// can't be read, and the caller fails closed.
func (lowering *lowering) literalMemberSlots(member *ast.Node) (slots []*checker.Type, key string, readable bool) {
	key, readable = lowering.literalMemberKey(member)
	if name := member.Name(); name != nil && ast.IsIdentifier(name) {
		if slot := lowering.slotType(name); slot != nil {
			return []*checker.Type{slot}, key, true
		}
	}
	literal := lowering.slotType(member.Parent)
	if literal == nil {
		return nil, key, true
	}
	if !readable {
		return nil, key, false
	}
	for _, slotMember := range lowering.literalSlotMembers(member.Parent, literal) {
		if property := lowering.checker.GetPropertyOfType(slotMember, key); property != nil {
			slots = append(slots, lowering.checker.GetTypeOfSymbol(property))
		}
	}
	return slots, key, true
}

// literalMemberKey is the key a member of an object literal declares its property under: its name's text, or
// for a computed name ([Symbol.iterator]), the name of the literal's own property it declares, the key tsc
// binds it under. ok is false when it's neither.
func (lowering *lowering) literalMemberKey(member *ast.Node) (key string, ok bool) {
	name := member.Name()
	if name == nil {
		return "", false
	}
	if ast.IsIdentifier(name) || ast.IsStringLiteral(name) || ast.IsNumericLiteral(name) {
		return name.Text(), true
	}
	for _, property := range lowering.checker.GetPropertiesOfType(lowering.checker.GetTypeAtLocation(member.Parent)) {
		if slices.Contains(property.Declarations(), member) {
			return property.Name(), true
		}
	}
	return "", false
}

// literalKeysAfter are the keys an object literal writes after one of its members, a spread, whose own fields of those
// names never reach the literal. A name that can't be read is left out, so the spread's field is judged all the same.
func (lowering *lowering) literalKeysAfter(member *ast.Node) map[string]bool {
	written := map[string]bool{}
	after := false
	for _, property := range member.Parent.AsObjectLiteralExpression().Properties.Nodes {
		if property == member {
			after = true
			continue
		}
		if key, readable := lowering.literalMemberKey(property); after && readable {
			written[key] = true
		}
	}
	return written
}

// literalMemberWidened judges own, the value of a literal's member, against each slot of its property
// (literalMemberSlots), as a property's initializer is judged against its own, and then, for a union slot,
// against each member's literal slot (memberLiteralSlotWidened). value is the node the value is judged at.
func (lowering *lowering) literalMemberWidened(
	member *ast.Node,
	value *ast.Node,
	own *checker.Type,
	slots []*checker.Type,
	key string,
) (*checker.Type, *widening) {
	var contextual *checker.Type
	for _, slot := range slots {
		contextual = slot
		if found := lowering.freshOrWidened(value, own, contextual); found != nil {
			return contextual, found
		}
	}
	if literal := lowering.slotType(member.Parent); literal != nil && len(slots) > 0 {
		return lowering.memberLiteralSlotWidened(value, member.Parent, own, literal, key, contextual)
	}
	return contextual, nil
}

// conditionalBranchInSlot is whether node is a branch of a conditional that goes straight into a typed
// slot. The conditional's own type, its branches' union reduced to the wider, is then held by nothing:
// the value goes into the slot, and refuseWidening judges each branch against that slot at the
// conditional (freshOrWidened's conditional arm). Judging a branch against the reduced union as well
// refused tsc's `this._alternatives = spec ? parseRange(spec) : emptyArray` (semver.ts:211, #2vjqseg),
// a never[] seen as Comparator[][] that no reference ever holds at that type, where the slot is
// readonly. A conditional with no slot keeps its implied target: in `const all = flag ? dogs :
// animals` the variable holds the union, and a push through it writes into either branch.
func (lowering *lowering) conditionalBranchInSlot(node *ast.Node) bool {
	child := node
	for child.Parent != nil && child.Parent.Kind == ast.KindParenthesizedExpression {
		child = child.Parent
	}
	parent := child.Parent
	if parent == nil || parent.Kind != ast.KindConditionalExpression {
		return false
	}
	conditional := parent.AsConditionalExpression()
	if conditional.WhenTrue != child && conditional.WhenFalse != child {
		return false
	}
	return viewSite(parent) && lowering.slotType(parent) != nil
}

// operandLanding is where an operand of ||, ?? or ?: lands, read up through parentheses and the nested
// operators of those three, which pass the landing down (Adamic's ruling on #r11wppy, applying #7n03qzg,
// Adamic.md#shapes.optional-widening and Adamic.md#classes.mutable-location-invariance). The operator's own type holds
// nothing, has no storage, and no name writes through it, so the operand is judged once, where the value goes:
//   - A declared slot (an annotated binding, parameter default or field, an argument's parameter, a
//     return or an arrow's body under a declared return type): slot is that slot's type, as if the
//     operand were written there, so a readonly T[] lowers and a T[] still refuses the mutable widening.
//   - A consumer that holds nothing (a spread's operand, a for...of's iterable): read is set, and the
//     operand is judged against the operator's implied type as a read (readWidened).
//
// Anything else answers neither, and the operand keeps the operator's implied type: an unannotated
// binding, whose inferred type is the mutable one, a receiver ((a || empty).push(x)), an assignment or
// an element write, a cast or a satisfies, an unannotated return. So does a declared slot the checker
// gives no type, which fails closed. Every later handle is judged at its own site, as always.
func (lowering *lowering) operandLanding(node *ast.Node) (slot *checker.Type, read bool) {
	value := node
	for value.Parent != nil && value.Parent.Kind == ast.KindParenthesizedExpression {
		value = value.Parent
	}
	operand := false
	for parent := value.Parent; parent != nil && passesLanding(parent, value); parent = value.Parent {
		operand = true
		value = parent
		for value.Parent != nil && value.Parent.Kind == ast.KindParenthesizedExpression {
			value = value.Parent
		}
	}
	parent := value.Parent
	if !operand || parent == nil {
		return nil, false
	}
	declared := false
	switch parent.Kind {
	case ast.KindVariableDeclaration, ast.KindParameter, ast.KindPropertyDeclaration:
		// An unannotated binding holds the operator's inferred type, which is mutable: no landing.
		declared = parent.Initializer() == value && parent.Type() != nil
	case ast.KindCallExpression:
		declared = parent.AsCallExpression().Expression != value
	case ast.KindNewExpression:
		declared = parent.AsNewExpression().Expression != value
	case ast.KindReturnStatement:
		function := parent
		for function != nil && !ast.IsFunctionLike(function) {
			function = function.Parent
		}
		declared = function != nil && function.Type() != nil
	case ast.KindArrowFunction:
		declared = parent.Body() == value && parent.Type() != nil
	case ast.KindSpreadElement:
		return nil, parent.AsSpreadElement().Expression == value
	case ast.KindForOfStatement:
		return nil, parent.AsForInOrOfStatement().Expression == value
	}
	if !declared {
		return nil, false
	}
	return lowering.slotType(value), false
}

// passesLanding is whether value, under its parentheses, is an operand of parent that the value passes
// through to parent's own landing: a conditional's branch, or either operand of || or ??.
func passesLanding(parent, value *ast.Node) bool {
	switch parent.Kind {
	case ast.KindConditionalExpression:
		conditional := parent.AsConditionalExpression()
		return conditional.WhenTrue == value || conditional.WhenFalse == value
	case ast.KindBinaryExpression:
		switch parent.AsBinaryExpression().OperatorToken.Kind {
		case ast.KindBarBarToken, ast.KindQuestionQuestionToken:
			return true
		}
	}
	return false
}

// readWidened judges an operand that lands where nothing holds it (operandLanding): a spread or a
// for...of reads its elements out once, so nothing writes through the operator's type, and the
// operand's own slots are covariant there, as a fresh container's are (freshOrWidened). What it holds
// is kept by the reader, an element bound to the loop's name or copied into the new array, so that is
// still walked as a view: `for (const list of dogLists || animalLists) list.push(cat)` writes a cat
// among the dogs. An operand that isn't a container pairing one in the implied type is judged as before.
func (lowering *lowering) readWidened(node *ast.Node, own *checker.Type, contextual *checker.Type) *widening {
	source, target := lowering.withoutUndefined(own), lowering.withoutUndefined(contextual)
	for _, viewed := range lowering.containers(target) {
		for _, inside := range lowering.containers(source) {
			if lowering.sameContainer(inside, viewed) {
				return lowering.widenedArguments(inside, viewed, false, nil, map[[2]*checker.Type]bool{})
			}
		}
	}
	return lowering.freshOrWidened(node, own, contextual)
}

// castSlotWidened judges an as or satisfies at a view site as the value it is: the cast's own type
// against the slot it goes into, as the default branch judges any other value there. The cast's relation
// to its operand is judged apart from it, and passing that says nothing of the slot, so without this
// inner satisfies string[] went into a (string | number)[] and wrote a number past the strings (#b6m00y7).
// The operand under the casts decides freshness, so a literal made right there stays fresh.
func (lowering *lowering) castSlotWidened(node *ast.Node) (*checker.Type, *checker.Type, *widening) {
	if !viewSite(node) {
		return nil, nil, nil
	}
	contextual := lowering.slotType(node)
	if contextual == nil {
		return nil, nil, nil
	}
	operand := ast.SkipParentheses(node)
	for operand.Kind == ast.KindAsExpression || operand.Kind == ast.KindSatisfiesExpression {
		operand = ast.SkipParentheses(operand.Expression())
	}
	own := lowering.checker.GetTypeAtLocation(node)
	return own, contextual, lowering.freshOrWidened(operand, own, contextual)
}

// castSlotRefusal refuses a cast whose own type goes into a slot that can write what it can't hold, the
// judgment castSlotWidened makes, for a checked cast, whose relation to its operand stringWideningRefusal
// leaves to cast.go.
func (lowering *lowering) castSlotRefusal(node *ast.Node) error {
	if lowering.nodeFsFileReadOnlyArgument(node) || lowering.regexCallbackIntrinsicView(node) {
		return nil
	}
	own, contextual, found := lowering.castSlotWidened(node)
	if found == nil {
		return nil
	}
	return lowering.wideningRefusal(node, own, contextual, found)
}

// An object literal written where a union goes is built as one of its members, so a property is
// judged against each member's own slot, not the union's property. For { kind: Kind.Text } |
// { kind: Kind.Count } that property is Kind.Text | Kind.Count, the whole open enum, which takes any
// number; the member it's built as promises one literal. Each member-literal slot the value can be
// assigned to is judged as if it were the only one; the union's own property stays the answer when
// none of them refuses. A value no member's slot takes reaches one only by tsc decomposing the union,
// and an open enum there is refused (openEnumTagDecomposed, #egmxf20), unless some member takes object,
// the literal, whole: it's built as that member, and another member's literal slot promises it nothing.
func (lowering *lowering) memberLiteralSlotWidened(
	node *ast.Node,
	object *ast.Node,
	own, literal *checker.Type,
	name string,
	contextual *checker.Type,
) (*checker.Type, *widening) {
	if literal.Flags()&checker.TypeFlagsUnion == 0 {
		return contextual, nil
	}
	for _, member := range literal.Types() {
		if member.Flags()&checker.TypeFlagsPrimitive != 0 {
			continue
		}
		property := lowering.checker.GetPropertyOfType(member, name)
		if property == nil {
			continue
		}
		slot := lowering.checker.GetNonNullableType(lowering.checker.GetTypeOfSymbol(property))
		if slot.Flags()&checker.TypeFlagsNumberLiteral == 0 && !lowering.numericEnum(lowering.enumIdentity(slot)) ||
			lowering.openNumericEnumType(slot) {
			continue
		}
		if lowering.openEnumTagDecomposed(own, slot) &&
			!lowering.takenWhole(lowering.checker.GetTypeAtLocation(object), literal) {
			return slot, &widening{source: own, target: slot, enum: true}
		}
		if !lowering.checker.IsTypeAssignableTo(own, slot) {
			continue
		}
		if found := lowering.freshOrWidened(node, own, slot); found != nil {
			return slot, found
		}
	}
	return contextual, nil
}

// takenWhole is whether some member of a union that isn't a primitive takes from as it is, so a value
// of type from goes in as that member, never by tsc decomposing the union.
func (lowering *lowering) takenWhole(from, union *checker.Type) bool {
	return slices.ContainsFunc(union.Types(), func(member *checker.Type) bool {
		return member.Flags()&checker.TypeFlagsPrimitive == 0 && lowering.checker.IsTypeAssignableTo(from, member)
	})
}

// openEnumTagDecomposed is whether own, a value's type, reaches slot, one member literal of a numeric enum,
// only by tsc decomposing a discriminated union: own is that enum's whole open type, or a union of two or
// more of its member literals, so the member the value is built as promises one literal it may not hold.
// A numeric enum holds any number (Adamic.md, adamic/enum-literal), and narrowing that excludes members by
// !== leaves the rest open too, so `kind !== Kind.Triangle` is still 7. One literal is the slot's own
// promise, and a slot that is the whole enum (an enum of one member) takes any number.
func (lowering *lowering) openEnumTagDecomposed(own, slot *checker.Type) bool {
	present := lowering.checker.GetNonNullableType(slot)
	if present.Flags()&checker.TypeFlagsNumberLiteral == 0 ||
		!lowering.numericEnum(lowering.enumIdentity(present)) ||
		lowering.openNumericEnumType(present) {
		return false
	}
	definedOwn := lowering.withoutUndefined(own)
	if lowering.openNumericEnumType(definedOwn) {
		return lowering.enumIdentity(lowering.checker.GetNonNullableType(definedOwn)) == lowering.enumIdentity(present)
	}
	members := lowering.definedMembers(definedOwn)
	if len(members) < 2 {
		return false
	}
	for _, member := range members {
		if member.Flags()&checker.TypeFlagsNumberLiteral == 0 ||
			lowering.enumIdentity(member) != lowering.enumIdentity(present) {
			return false
		}
	}
	return true
}

func (lowering *lowering) wideningRefusal(node *ast.Node, own, contextual *checker.Type, found *widening) error {
	if found.declaredKey != "" {
		return lowering.declaredKeyRefusal(node, own, contextual, found)
	}
	if found.genericMethod != "" {
		return lowering.notYet(node, "a generic method "+
			found.genericMethod+
			" of type "+
			lowering.checker.TypeToString(found.source)+
			" seen as "+
			lowering.checker.TypeToString(found.target))
	}
	if found.unfixedGeneric {
		return lowering.notYet(node, "a generic function of type "+
			lowering.checker.TypeToString(found.source)+
			" seen as "+
			lowering.checker.TypeToString(found.target)+
			", which doesn't fix every type parameter it's instantiated with, so one falls back to a constraint holding any")
	}
	if found.functionAsObject {
		// Adamic's ruling on #ppkjh2p: NotYet in .ts, where a view of a function's own properties could be built,
		// and Refused in .a.
		what := "a function value of type " +
			lowering.checker.TypeToString(found.source) +
			" seen as " +
			lowering.checker.TypeToString(found.target) +
			", an object type without a call signature, whose properties would be read off the function"
		if strings.HasSuffix(lowering.program.FileName(ast.GetSourceFileOfNode(node)), ".a") {
			return &Refused{
				Where: lowering.stopWhere(stopSite{node: node, function: -1, statement: -1}),
				What:  what,
				Fix:   "give the type the function's call signature, or hand an object holding the members it names (adamic/invariant-mutable)",
			}
		}
		return lowering.notYet(node, what)
	}
	if found.enum {
		if enumObjectSymbol(found.target) != nil {
			return &Refused{
				Where: lowering.program.Where(node),
				What: "a structural object seen as " +
					lowering.checker.TypeToString(found.target) +
					"; the complete enum shape is unproven",
				Fix: "use the enum's runtime object or a typeof alias, or give the ordinary object an explicit interface",
			}
		}
		if lowering.flagEnum(lowering.enumIdentity(found.target)) &&
			!lowering.numericEnum(lowering.enumIdentity(found.target)) {
			return lowering.flagWriteRefusal(node, found.target)
		}
		if lowering.numericEnum(lowering.enumIdentity(found.target)) ||
			lowering.numericEnum(lowering.enumIdentity(found.source)) {
			return &Refused{
				Where: lowering.program.Where(node),
				What: "an unproven value assigned to a numeric literal or enum member slot " +
					lowering.checker.TypeToString(found.target),
				Fix: "compare with this literal and return that constant, or widen the slot to the whole numeric enum or number (adamic/enum-literal)",
			}
		}
		return &Refused{
			Where: lowering.program.Where(node),
			What: "an arbitrary number or a value from another enum assigned to " +
				lowering.checker.TypeToString(found.target) +
				"; its members are a closed union",
			Fix: "use a declared member of this enum, or compare the number with its members and return the matching member (adamic/enum-members)",
		}
	}
	what := "a value of type " +
		lowering.checker.TypeToString(own) +
		" seen as " +
		lowering.checker.TypeToString(contextual) +
		", which can write " +
		lowering.checker.TypeToString(found.target) +
		" where " +
		lowering.checker.TypeToString(found.source) +
		" is read"
	fix := "make the wider type readonly (readonly T[], ReadonlyMap, readonly fields), which can't write; or copy the value ([...items], { ...item }) (adamic/invariant-mutable)"
	if found.parameter {
		what = "a function taking " +
			lowering.checker.TypeToString(found.source) +
			" seen as one taking " +
			lowering.checker.TypeToString(found.target) +
			" (tsc relates a method's parameters both ways), so it can be handed what it can't take"
		fix = "write the method as a property holding a function (handle: (animal: Animal) => void), which tsc checks one way, or take the wider type in the method (method-signature-style)"
	}
	if found.methodField != "" {
		what = "a value of type " +
			lowering.checker.TypeToString(own) +
			" seen as " +
			lowering.checker.TypeToString(contextual) +
			", whose method " +
			found.methodField +
			" becomes a writable field: a write of " +
			lowering.checker.TypeToString(found.target) +
			" would replace a method of type " +
			lowering.checker.TypeToString(found.source)
		fix = "make " +
			found.methodField +
			" readonly in the type it's seen as (readonly " +
			found.methodField +
			": ...), or declare it there as a method, which isn't written (adamic/invariant-mutable)"
	}
	if found.readonlyField != "" {
		what = "a value of type " +
			lowering.checker.TypeToString(own) +
			" seen as " +
			lowering.checker.TypeToString(contextual) +
			", whose readonly field " +
			found.readonlyField +
			" becomes writable: a readonly field may hold something narrower than " +
			lowering.checker.TypeToString(found.source) +
			", which a write of " +
			lowering.checker.TypeToString(found.target) +
			" would replace"
		fix = "keep " +
			found.readonlyField +
			" readonly in the type it's seen as, or copy the value ({ ...value }) (adamic/invariant-mutable)"
	}
	if found.target.Flags()&checker.TypeFlagsTypeParameter != 0 {
		what = "a value of type " +
			lowering.checker.TypeToString(found.source) +
			" seen as " +
			lowering.checker.TypeToString(found.target) +
			", a type parameter whose constraint " +
			lowering.checker.TypeToString(lowering.checker.GetBaseConstraintOfType(found.target)) +
			" can be written, so it can write what " +
			lowering.checker.TypeToString(found.source) +
			" can't hold"
		fix = "take it as " +
			lowering.checker.TypeToString(found.source) +
			", or constrain " +
			lowering.checker.TypeToString(found.target) +
			" to something readonly, which can't write (adamic/invariant-mutable)"
	}
	return &Refused{Where: lowering.program.Where(node), What: what, Fix: fix}
}
