package lower

import (
	"reflect"
	"strconv"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// maximumGenericDepth is how many instantiations of generic functions may be lowered inside one
// another. Ordinary programs nest a few; a function that calls itself with an ever larger type
// (polymorphic recursion) would instantiate without end, and 0.1 refuses it (Adamic.md).
const maximumGenericDepth = 32

// instantiateFunction lowers a generic module function for the type arguments of one call, once per
// distinct set of checker type identities, as a generic class is (instantiate). Within it,
// each type parameter is what this call made it.
//
// The checker resolves the call's signature with its type arguments substituted, but doesn't export
// the mapping itself, so it's read back the way it was made: each declared parameter's type, and the
// result's, against the resolved signature's, through arrays and tuples. A type parameter that can't
// be read back that way is left unmapped, and the body says not yet wherever it needs to know it.
func (lowering *lowering) instantiateFunction(call *ast.Node, declaration *ast.Node) (int, error) {
	return lowering.instantiateFunctionSignature(call, declaration, lowering.checker.GetResolvedSignature(call))
}

func (lowering *lowering) instantiateFunctionSignature(
	call *ast.Node,
	declaration *ast.Node,
	resolved *checker.Signature,
) (int, error) {
	target := lowering.checker.GetSignatureFromDeclaration(declaration)
	if resolved == nil || target == nil {
		return 0, lowering.notYet(call, "a call to a generic function whose signature the checker didn't resolve")
	}
	concreteTypes := lowering.instanceTypes(declaration, target, resolved)
	given := resolved.Parameters()

	// An explicit type argument can make tsc view a mutable argument through a wider type without
	// giving the argument that contextual type. Judge the instantiated parameter directly: the
	// ordinary refusal walk cannot see this view at the argument node.
	if call.Kind == ast.KindCallExpression &&
		call.AsCallExpression().TypeArguments != nil &&
		len(call.AsCallExpression().TypeArguments.Nodes) > 0 {
		for index, argument := range call.AsCallExpression().Arguments.Nodes {
			if index >= len(given) ||
				argument.Kind == ast.KindObjectLiteralExpression ||
				argument.Kind == ast.KindArrayLiteralExpression {
				continue
			}
			from, to := lowering.checker.GetTypeAtLocation(argument), lowering.checker.GetTypeOfSymbol(given[index])
			if found := lowering.widened(from, to, map[[2]*checker.Type]bool{}); found != nil {
				return 0, &Refused{
					Where: lowering.program.Where(argument),
					What: "a type argument makes a value of type " +
						lowering.checker.TypeToString(from) +
						" seen as " +
						lowering.checker.TypeToString(to) +
						", which can write " +
						lowering.checker.TypeToString(found.target) +
						" where " +
						lowering.checker.TypeToString(found.source) +
						" is read",
					Fix: "use the value's invariant type argument, or make the parameter readonly (adamic/invariant-mutable)",
				}
			}
		}
	}

	concreteTypes = lowering.genericVoidCallBindings(declaration, target, resolved, concreteTypes)
	if refuseGenericVoidReadsError := lowering.refuseGenericVoidReads(
		call,
		declaration,
		concreteTypes,
		target,
		resolved,
	); refuseGenericVoidReadsError != nil {
		return 0, refuseGenericVoidReadsError
	}

	substitution := map[*checker.Type]ir.Type{}

	owner := -1
	if local, ok := lowering.locals[lowering.symbol(
		declaration.Name(),
	)]; ok && lowering.result.Locals[local].NestedFunction < 0 {
		owner = lowering.result.Locals[local].Function
	}
	key := lowering.program.Where(declaration)
	name := declaration.Name().Text()
	if owner >= 0 {
		key += ",frame:" + strconv.Itoa(owner)
	}
	for _, parameter := range declaration.TypeParameters() {
		parameterType := lowering.checker.GetTypeAtLocation(parameter.Name())
		concrete, isKnown := concreteTypes[parameterType]
		if !isKnown {
			// Not read back (it stands only inside a union or an object, Result<Value>, and the call's
			// mapper names another declaration's binders or can't be read, instanceTypes): left
			// unmapped, so whatever in the body needs to know how it's held says not yet, there.
			key += ",unread"
			name += "_unread"
			continue
		}
		held, hasRepresentation := lowering.representation(concrete)
		if !hasRepresentation {
			key += ",unread"
			name += "_unread"
			continue
		}
		substitution[parameterType] = held
		key += "," + lowering.genericTypeKey(concrete)
	}
	mapper := lowering.instanceMapper(declaration, concreteTypes)
	if typeArgumentsError := lowering.typeArgumentsHeldOtherwise(
		call,
		declaration,
		lowering.requestMapper(declaration, target, resolved, mapper),
	); typeArgumentsError != nil {
		return 0, typeArgumentsError
	}
	// Every request is judged, hit or miss, before the table is read: a body shared by requests that
	// differ, an unread parameter's, is judged with that parameter unmapped (lowering_predicates_branded.go).
	if brandedRequestError := lowering.brandedRequest(
		key,
		declaration,
		mapper,
	); brandedRequestError != nil {
		return 0, brandedRequestError
	}
	if existing, isLowered := lowering.genericInstances[key]; isLowered {
		return existing, nil
	}
	if lowering.genericDepth >= maximumGenericDepth {
		return 0, &Refused{
			Where: lowering.program.Where(call),
			What:  "a generic function instantiated without end (polymorphic recursion)",
			Fix:   "call it with the same type arguments it was called with, or write a function per type",
		}
	}

	source := lowering.sourceIdentity(declaration)
	for _, parameter := range declaration.TypeParameters() {
		concrete := concreteTypes[lowering.checker.GetTypeAtLocation(parameter.Name())]
		if concrete != nil {
			source.Specialization += ";" + lowering.sourceTypeKey(concrete, map[*checker.Type]bool{})
		} else {
			source.Specialization += ";unread"
		}
	}
	index := len(lowering.result.Functions)
	name += "_" + strconv.Itoa(index)
	lowering.result.Functions = append(
		lowering.result.Functions,
		ir.Function{Name: name, Source: source, Closure: owner >= 0, NestedParent: owner + 1},
	)
	if lowering.genericInstances == nil {
		lowering.genericInstances = map[string]int{}
	}
	lowering.genericInstances[key] = index

	// Lower with this instantiation's meaning of each type parameter, and locals of its own, outside
	// whatever function or closure called it.
	outerSubstitution, outerLocals, outerClosures, outerTypeMapper :=
		lowering.substitution, lowering.locals, lowering.closures, lowering.typeMapper
	lowering.substitution, lowering.closures = substitution, nil
	// Validation may return before body lowering; restore the caller on every exit.
	defer func() {
		lowering.substitution, lowering.locals, lowering.closures, lowering.typeMapper =
			outerSubstitution, outerLocals, outerClosures, outerTypeMapper
	}()
	if owner >= 0 {
		for proven, held := range outerSubstitution {
			if _, ok := substitution[proven]; !ok {
				substitution[proven] = held
			}
		}
		lowering.closures = append(append([]int{}, outerClosures...), index)
	}
	lowering.typeMapper = mapper
	if refuseInstantiatedMutationError := lowering.refuseInstantiatedMutation(
		declaration,
	); refuseInstantiatedMutationError != nil {
		return 0, refuseInstantiatedMutationError
	}
	lowering.locals = map[*ast.Symbol]int{}
	for symbol, local := range outerLocals {
		if lowering.result.Locals[local].Global || owner >= 0 {
			lowering.locals[symbol] = local
		}
	}
	lowering.genericDepth++
	defer func() {
		lowering.genericDepth--
	}()
	if owner >= 0 {
		lowering.closureRecords = append(lowering.closureRecords, closureRecord{
			proven:   lowering.concrete(lowering.checker.GetTypeAtLocation(declaration.Name())),
			function: index,
			node:     declaration,
		})
	}
	if lowerFunctionError := lowering.lowerFunction(index, declaration, -1); lowerFunctionError != nil {
		return 0, lowerFunctionError
	}
	return index, nil
}

// instanceTypes is what each of declaration's type parameters stands for in the instance a call resolved
// to resolved lowers, read back from target, declaration's own signature, against resolved: the one
// reading instantiateFunctionSignature lowers the instance by, and certificate A's and B's storage
// condition reads the instance's result by (overloadCertificateStorage), so the two never disagree.
func (lowering *lowering) instanceTypes(
	declaration *ast.Node,
	target, resolved *checker.Signature,
) map[*checker.Type]*checker.Type {
	concreteTypes := map[*checker.Type]*checker.Type{}
	// Class-generic calls supply this callee's resolved mapper. Ordinary recursive
	// calls must infer their own arguments: the outer mapper can still describe the
	// same declaration's previous instantiation, as nest<T>([item], depth - 1) does.
	if lowering.genericUsesClasses(declaration, map[*ast.Node]bool{}) {
		for _, parameter := range declaration.TypeParameters() {
			declaredType := lowering.checker.GetTypeAtLocation(parameter.Name())
			concrete := lowering.concrete(declaredType)
			if concrete != declaredType && concrete.Flags()&checker.TypeFlagsTypeParameter == 0 {
				concreteTypes[declaredType] = concrete
			}
		}
	}
	declared, given := target.Parameters(), resolved.Parameters()
	for index := range declared {
		if index < len(given) {
			lowering.inferTypes(
				lowering.checker.GetTypeOfSymbol(declared[index]),
				lowering.checker.GetTypeOfSymbol(given[index]),
				concreteTypes,
			)
		}
	}
	lowering.inferTypes(
		lowering.checker.GetReturnTypeOfSignature(target),
		lowering.checker.GetReturnTypeOfSignature(resolved),
		concreteTypes,
	)
	// A type parameter standing in an anonymous object's property, host: { create: () => T }, has no
	// reference or call signature to be read back through, so it's read from the mapper the checker
	// instantiated resolved with, as classGenericCall reads it (#vks2w2y). Only when resolved instantiates
	// target itself: an overload's resolved signature is another declaration's, and its mapper names that
	// one's binders. Only a binder some declared parameter holds inside an anonymous object's property
	// (binderInAnonymousProperty), or one held beside only undefined, null or void, which a resolved
	// undefined or void absorbs (binderBesideNullish, #hm6sc4z), or one whose object literal is judged by what the
	// caller's type makes of its slot (binderOfMappedLiteral, #j21r0ss): reading every unread binder this way is
	// #c0cn7x8's own head, which moves pins that stop on an unread T today. A binding read back above stays, and an
	// unreadable mapper leaves the parameter unread.
	if resolved.Target() == target {
		field := reflect.ValueOf(resolved).Elem().FieldByName("mapper")
		if field.IsValid() && field.Kind() == reflect.Pointer && !field.IsNil() {
			// Unsafe: the field is the checker's *TypeMapper, which typeMapper stands for and only hands back to
			// the checker, never reading through it.
			mapper := (*typeMapper)(field.UnsafePointer())
			for _, parameter := range declaration.TypeParameters() {
				declaredType := lowering.checker.GetTypeAtLocation(parameter.Name())
				if _, isKnown := concreteTypes[declaredType]; isKnown || !(lowering.binderInAnonymousProperty(
					target,
					declaredType,
				) || lowering.binderBesideNullish(target, declaredType) ||
					lowering.binderOfMappedLiteral(declaration, declaredType)) {
					continue
				}
				concrete := lowering.concrete(instantiateType(lowering.checker, declaredType, mapper))
				if concrete != nil && concrete != declaredType && concrete.Flags()&checker.TypeFlagsTypeParameter == 0 {
					concreteTypes[declaredType] = concrete
				}
			}
		}
	}
	return concreteTypes
}

// binderInAnonymousProperty is whether one of target's declared parameters holds binder inside a function
// an anonymous object's property holds, at any depth: through unions, intersections, a reference's type
// arguments, and an anonymous type's call signatures and properties. Each type is walked once. A binder held
// as a data property's own type, n: { readonly kind: K }, isn't one: bound, it lets the branded rule judge
// a lying predicate's target at the instance, which then traps at run time where Node runs
// (TestBrandedSupertypeStaysNotYet's generic anonymous argument, J-0dj8h8g), so it stays unread, #c0cn7x8's.
func (lowering *lowering) binderInAnonymousProperty(target *checker.Signature, binder *checker.Type) bool {
	visited := map[[2]any]bool{}
	var holds func(proven *checker.Type, inProperty bool) bool
	holds = func(proven *checker.Type, inProperty bool) bool {
		if proven == nil || visited[[2]any{proven, inProperty}] {
			return false
		}
		visited[[2]any{proven, inProperty}] = true
		if proven == binder {
			return inProperty
		}
		if proven.Flags()&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0 {
			for _, member := range proven.Types() {
				if holds(member, inProperty) {
					return true
				}
			}
			return false
		}
		if proven.Flags()&checker.TypeFlagsObject == 0 {
			return false
		}
		if proven.ObjectFlags()&checker.ObjectFlagsReference != 0 {
			for _, argument := range lowering.checker.GetTypeArguments(proven) {
				if holds(argument, inProperty) {
					return true
				}
			}
		}
		if proven.ObjectFlags()&checker.ObjectFlagsAnonymous == 0 {
			return false
		}
		for _, signature := range lowering.checker.GetSignaturesOfType(proven, checker.SignatureKindCall) {
			for _, parameter := range signature.Parameters() {
				if holds(lowering.checker.GetTypeOfSymbol(parameter), inProperty) {
					return true
				}
			}
			if holds(lowering.checker.GetReturnTypeOfSignature(signature), inProperty) {
				return true
			}
		}
		for _, property := range lowering.checker.GetPropertiesOfType(proven) {
			held := lowering.checker.GetTypeOfSymbol(property)
			if holds(
				held,
				inProperty || len(lowering.checker.GetSignaturesOfType(held, checker.SignatureKindCall)) > 0,
			) {
				return true
			}
		}
		return false
	}
	for _, parameter := range target.Parameters() {
		if holds(lowering.checker.GetTypeOfSymbol(parameter), false) {
			return true
		}
	}
	return false
}

// binderOfMappedLiteral is whether a function's body gives an object literal to a mapped type over binder's keys, a {}
// for a Partial<T>, which is judged by what the caller's type makes of it (callerPartMapped). Every module's refusals,
// which record those literals, are walked before any body lowers.
func (lowering *lowering) binderOfMappedLiteral(declaration *ast.Node, binder *checker.Type) bool {
	for literal, slots := range lowering.callerPartLiterals {
		inside := literal
		for inside != nil && inside != declaration {
			inside = inside.Parent
		}
		if inside == nil {
			continue
		}
		for _, slot := range slots {
			if mappedKeys(lowering.checker, slot).AsIndexType().Target() == binder {
				return true
			}
		}
	}
	return false
}

// binderBesideNullish is whether target holds binder as a union member beside only undefined, null or void,
// in a declared parameter's type or its return, or in a function's parameter or return inside one, at any
// depth through unions, a reference's type arguments and an anonymous type's call signatures:
// callback: (element: T, index: number) => U | undefined. A resolved undefined or void absorbs the
// binder's own member there (U | undefined given void is void), so inference reads nothing back, though the
// checker's mapper holds the binding (#hm6sc4z, Adamic.md#nullability.nullable-type-parameter). A binder beside a
// non-nullish member, combine's T | T[] | undefined, isn't one. Each type is walked once.
func (lowering *lowering) binderBesideNullish(target *checker.Signature, binder *checker.Type) bool {
	visited := map[*checker.Type]bool{}
	var holds func(proven *checker.Type) bool
	holds = func(proven *checker.Type) bool {
		if proven == nil || visited[proven] {
			return false
		}
		visited[proven] = true
		if proven.Flags()&checker.TypeFlagsUnion != 0 {
			beside, others := false, true
			for _, member := range proven.Types() {
				if member == binder {
					beside = true
				} else if member.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsNull|checker.TypeFlagsVoid) == 0 {
					others = false
				}
			}
			if beside && others {
				return true
			}
			for _, member := range proven.Types() {
				if holds(member) {
					return true
				}
			}
			return false
		}
		if proven.Flags()&checker.TypeFlagsObject == 0 {
			return false
		}
		if proven.ObjectFlags()&checker.ObjectFlagsReference != 0 {
			for _, argument := range lowering.checker.GetTypeArguments(proven) {
				if holds(argument) {
					return true
				}
			}
		}
		if proven.ObjectFlags()&checker.ObjectFlagsAnonymous == 0 {
			return false
		}
		for _, signature := range lowering.checker.GetSignaturesOfType(proven, checker.SignatureKindCall) {
			for _, parameter := range signature.Parameters() {
				if holds(lowering.checker.GetTypeOfSymbol(parameter)) {
					return true
				}
			}
			if holds(lowering.checker.GetReturnTypeOfSignature(signature)) {
				return true
			}
		}
		return false
	}
	for _, parameter := range target.Parameters() {
		if holds(lowering.checker.GetTypeOfSymbol(parameter)) {
			return true
		}
	}
	return holds(lowering.checker.GetReturnTypeOfSignature(target))
}

// instanceMapper is the type mapper an instance's body is lowered under: each type parameter read back
// mapped to what it stands for, or, when none is, the mapper in force.
func (lowering *lowering) instanceMapper(
	declaration *ast.Node,
	concreteTypes map[*checker.Type]*checker.Type,
) *typeMapper {
	sources, targets := []*checker.Type{}, []*checker.Type{}
	for _, parameter := range declaration.TypeParameters() {
		parameterType := lowering.checker.GetTypeAtLocation(parameter.Name())
		if concrete, ok := concreteTypes[parameterType]; ok {
			sources, targets = append(sources, parameterType), append(targets, concrete)
		}
	}
	if len(sources) == 0 {
		return lowering.typeMapper
	}
	return newTypeMapper(sources, targets)
}

// genericTypeKey is the shared identity key for class and function type arguments.
// Keep the concrete representatives in instantiated, the type universe the cycle
// finder already visits. Checker identity includes union members, nested containers,
// signatures and structural fields; a native representation alone loses those facts.
// This is also where nullable representations can extend the key.
func (lowering *lowering) genericTypeKey(proven *checker.Type) string {
	held, known := lowering.representation(proven)
	if !known {
		return "unread"
	}
	for index, representative := range lowering.instantiated {
		if identicalTypes(lowering.checker, proven, representative) {
			return typeName(held) + ":" + strconv.Itoa(index)
		}
	}
	index := len(lowering.instantiated)
	lowering.instantiated = append(lowering.instantiated, proven)
	return typeName(held) + ":" + strconv.Itoa(index)
}

// refuseInstantiatedMutation checks writes whose safety depends on a type parameter's constraint.
// TypeScript checks the generic body against the constraint, so Pack extends Animal[] permits a Cat
// to be pushed. An instantiation with Pack = Dog[] would then put that Cat in a Dog[]; monomorphizing
// the body must recheck that write against Dog rather than trusting the wider constraint.
// JSON inputs also need their concrete schemas checked before lowering can erase their types.
func (lowering *lowering) refuseInstantiatedMutation(declaration *ast.Node) error {
	var refused error
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if refused != nil {
			return true
		}
		if node.Kind == ast.KindCallExpression {
			call := node.AsCallExpression()
			callee := ast.SkipParentheses(call.Expression)
			if callee.Kind == ast.KindPropertyAccessExpression &&
				callee.Name().Text() == "stringify" &&
				lowering.isLibraryGlobal(callee.AsPropertyAccessExpression().Expression, "JSON") {
				for _, argument := range call.Arguments.Nodes {
					if checkInstantiatedJsonInputError := lowering.checkInstantiatedJsonInput(
						argument,
					); checkInstantiatedJsonInputError != nil {
						refused = checkInstantiatedJsonInputError
						return true
					}
				}
			}
			if callee.Kind == ast.KindPropertyAccessExpression {
				receiver := callee.AsPropertyAccessExpression().Expression
				argumentIndex, typeIndex := -1, -1
				switch callee.Name().Text() {
				case "push", "add":
					argumentIndex, typeIndex = 0, 0
				case "set":
					argumentIndex, typeIndex = 1, 1
				}
				concrete := lowering.concrete(lowering.checker.GetTypeAtLocation(receiver))
				if argumentIndex < 0 ||
					concrete.Flags()&checker.TypeFlagsObject == 0 ||
					concrete.ObjectFlags()&checker.ObjectFlagsReference == 0 {
					return node.ForEachChild(visit)
				}
				arguments := lowering.checker.GetTypeArguments(concrete)
				if argumentIndex >= 0 && argumentIndex < len(call.Arguments.Nodes) && typeIndex < len(arguments) {
					argument := call.Arguments.Nodes[argumentIndex]
					from, to := lowering.concrete(lowering.checker.GetTypeAtLocation(argument)), arguments[typeIndex]
					if !lowering.checker.IsTypeAssignableTo(from, to) {
						refused = &Refused{
							Where: lowering.program.Where(argument),
							What: "instantiating a generic function makes a value of type " +
								lowering.checker.TypeToString(from) +
								" written where " +
								lowering.checker.TypeToString(to) +
								" is read",
							Fix: "make the collection readonly, or use a type parameter for the value being written (adamic/invariant-mutable)",
						}
						return true
					}
				}
			}
		}
		return node.ForEachChild(visit)
	}
	declaration.ForEachChild(visit)
	return refused
}

// inferTypes records what each type parameter in declared stands for, by where it stands in
// instantiated: the type itself, a referenced type's arguments, or a function's parameters and
// result. The caller's type mapper makes an outer function's parameter concrete before it is saved,
// so a generic function calling another with its own type parameter passes the concrete type on.
// Mutates: into is the caller's map of what each binder stands for, which this fills where a binder has no entry.
func (lowering *lowering) inferTypes(
	declared *checker.Type,
	instantiated *checker.Type,
	into map[*checker.Type]*checker.Type,
) {
	if declared == nil || instantiated == nil {
		return
	}
	// A NoInfer<T> stands where its T does (withoutNoInfer): the binders inside a parameter declared
	// NoInfer<readonly T[][]> are read back through the array as T's would be (#dwr9t5a).
	lowering.inferUnwrappedTypes(withoutNoInfer(declared), withoutNoInfer(instantiated), into)
}

// inferUnwrappedTypes is inferTypes for declared and instantiated with any NoInfer around them already taken off.
// Mutates: into is inferTypes' map, which this fills where a binder has no entry.
func (lowering *lowering) inferUnwrappedTypes(
	declared *checker.Type,
	instantiated *checker.Type,
	into map[*checker.Type]*checker.Type,
) {
	// Optional implementation parameters and results can wrap the same generic
	// binder that the resolved overload exposes directly. Infer from the present
	// member; an absent argument supplies no evidence about that binder.
	if declared.Flags()&checker.TypeFlagsUnion != 0 && lowering.censusHasUndefined(declared) {
		present := []*checker.Type{}
		for _, member := range declared.Types() {
			if member.Flags()&checker.TypeFlagsUndefined == 0 {
				present = append(present, member)
			}
		}
		given := instantiated
		if lowering.censusHasUndefined(given) && given.Flags()&checker.TypeFlagsUnion != 0 {
			members := []*checker.Type{}
			for _, member := range given.Types() {
				if member.Flags()&checker.TypeFlagsUndefined == 0 {
					members = append(members, member)
				}
			}
			given = lowering.checker.GetUnionType(members)
		}
		// GetNonNullableType also turns a rigid T into T & {}. Removing only
		// the optional member preserves the binder we are trying to infer.
		if len(present) == 1 && given.Flags()&checker.TypeFlagsUndefined == 0 {
			lowering.inferTypes(present[0], given, into)
		}
		return
	}
	if declared.Flags()&checker.TypeFlagsUnion != 0 {
		var missing *checker.Type
		for _, member := range declared.Types() {
			known, found := into[member]
			if !found && member.Flags()&checker.TypeFlagsTypeParameter != 0 {
				if missing != nil {
					return // More than one unknown binder has no unique witness.
				}
				missing = member
				continue
			}
			if !found {
				known = lowering.concrete(member)
			}
			if !lowering.checker.IsTypeAssignableTo(known, lowering.concrete(instantiated)) {
				return
			}
		}
		if missing != nil {
			into[missing] = lowering.concrete(instantiated)
		}
		return
	}
	if declared.Flags()&checker.TypeFlagsTypeParameter != 0 {
		if _, isSet := into[declared]; !isSet {
			into[declared] = lowering.concrete(instantiated)
		}
		return
	}
	if declared.Flags()&checker.TypeFlagsObject != 0 && instantiated.Flags()&checker.TypeFlagsObject != 0 {
		if declared.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
			instantiated.ObjectFlags()&checker.ObjectFlagsReference != 0 {
			declaredArguments, instantiatedArguments := lowering.checker.GetTypeArguments(
				declared,
			), lowering.checker.GetTypeArguments(instantiated)
			for index := range declaredArguments {
				if index < len(instantiatedArguments) {
					lowering.inferTypes(declaredArguments[index], instantiatedArguments[index], into)
				}
			}
		}
		declaredSignatures, instantiatedSignatures := lowering.checker.GetSignaturesOfType(
			declared,
			checker.SignatureKindCall,
		), lowering.checker.GetSignaturesOfType(instantiated, checker.SignatureKindCall)
		if len(declaredSignatures) > 0 && len(instantiatedSignatures) > 0 {
			declaredParameters, instantiatedParameters :=
				declaredSignatures[0].Parameters(), instantiatedSignatures[0].Parameters()
			for index := range declaredParameters {
				if index < len(instantiatedParameters) {
					lowering.inferTypes(
						lowering.checker.GetTypeOfSymbol(declaredParameters[index]),
						lowering.checker.GetTypeOfSymbol(instantiatedParameters[index]),
						into,
					)
				}
			}
			lowering.inferTypes(
				lowering.checker.GetReturnTypeOfSignature(declaredSignatures[0]),
				lowering.checker.GetReturnTypeOfSignature(instantiatedSignatures[0]),
				into,
			)
			// A binder standing only in a claim, test: (n: Node) => n is T, is read from the claim the
			// instantiated signature makes of the same parameter, so the body is lowered per instance and a
			// call through test is judged at the instance's own type rather than shared unread (#fx9waqy).
			declaredClaim, instantiatedClaim := predicateOfSignature(
				lowering.checker,
				declaredSignatures[0],
			), predicateOfSignature(lowering.checker, instantiatedSignatures[0])
			if declaredClaim != nil &&
				instantiatedClaim != nil &&
				declaredClaim.Kind() == instantiatedClaim.Kind() &&
				declaredClaim.ParameterIndex() == instantiatedClaim.ParameterIndex() {
				lowering.inferTypes(declaredClaim.Type(), instantiatedClaim.Type(), into)
			}
		}
	}
}

// JSON descriptors must be checked against the actual type arguments too. Without
// this check a type parameter can hide a container inside the scalar union schema.
func (lowering *lowering) checkInstantiatedJsonInput(node *ast.Node) error {
	bare := ast.SkipParentheses(node)
	if bare.Kind == ast.KindNullKeyword {
		return nil
	}
	if bare.Kind == ast.KindArrayLiteralExpression {
		for _, element := range bare.AsArrayLiteralExpression().Elements.Nodes {
			if element.Kind == ast.KindSpreadElement || element.Kind == ast.KindOmittedExpression {
				continue
			}
			if checkInstantiatedJsonInputError := lowering.checkInstantiatedJsonInput(
				element,
			); checkInstantiatedJsonInputError != nil {
				return checkInstantiatedJsonInputError
			}
		}
		return nil
	}
	if bare.Kind == ast.KindObjectLiteralExpression {
		for _, field := range bare.AsObjectLiteralExpression().Properties.Nodes {
			if field.Kind == ast.KindPropertyAssignment {
				if checkInstantiatedJsonInputError := lowering.checkInstantiatedJsonInput(
					field.AsPropertyAssignment().Initializer,
				); checkInstantiatedJsonInputError != nil {
					return checkInstantiatedJsonInputError
				}
			}
		}
		return nil
	}
	concrete := lowering.concrete(lowering.checker.GetTypeAtLocation(bare))
	if concrete.Flags()&checker.TypeFlagsUnion != 0 {
		held, known := lowering.representation(concrete)
		if known && held == ir.Union {
			for _, member := range concrete.Types() {
				if lowering.isArrayType(member) {
					return lowering.notYet(bare, "JSON.stringify unions containing arrays (adamic/json-union-array)")
				}
			}
		}
	}
	_, jsonTypeError := lowering.jsonType(bare, concrete, 0)
	return jsonTypeError
}
