package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// callerPartWalk relates a value's type to its slot's, for the caller's parts alone: everything else about the two
// is the other rules' to judge.
type callerPartWalk struct {
	lowering *lowering
	// passed are the pairs related so far, or being related further up the walk. A pair that fails takes back every
	// one passed since it started, which may have leaned on it.
	passed map[[2]*checker.Type]bool
	order  [][2]*checker.Type
	// givenNesting and promisedNesting guard the two sides, so a generic that grows as it's walked ends.
	givenNesting, promisedNesting typeNesting
	// conditionals is how many conditional types are open on the walk's path.
	conditionals int
	// literals are the object literals judged at each instance instead, kept only where defers is set, by a caller that
	// hands them to objectLiteral.
	literals []callerPartLiteral
	defers   bool
	// reading are the names whose initializers value is reading, so a const made from itself ends.
	reading map[*ast.Node]bool
}

// callerPartLiteral is an object literal and the mapped type over a keyof it's given to.
type callerPartLiteral struct {
	literal *ast.Node
	slot    *checker.Type
}

// fits finds a caller's part a slot of type promised holds that a value of type given isn't shown to give, or one given
// holds that the slot can write otherwise, or returns nil.
func (walk *callerPartWalk) fits(given, promised *checker.Type) *callerPart {
	from, to := withoutSubstitution(given), withoutSubstitution(promised)
	if from == nil || to == nil || from == to || from.Flags()&(checker.TypeFlagsNever|checker.TypeFlagsAny) != 0 {
		return nil
	}
	if !walk.lowering.holdsCallerPart(to) && !walk.lowering.holdsCallerPart(from) {
		return nil
	}
	pair := [2]*checker.Type{from, to}
	if walk.passed[pair] {
		return nil
	}
	start := len(walk.order)
	walk.passed[pair] = true
	walk.order = append(walk.order, pair)
	found := walk.relate(from, to)
	if found != nil {
		for _, leaned := range walk.order[start:] {
			delete(walk.passed, leaned)
		}
		walk.order = walk.order[:start]
	}
	return found
}

func (walk *callerPartWalk) relate(from, to *checker.Type) *callerPart {
	lowering := walk.lowering
	if from.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range from.Types() {
			if found := walk.fits(member, to); found != nil {
				if found.source == member && lowering.isCallerPart(found.target) {
					// The value is any of the union's members, so the stop names it whole.
					found.source = from
				}
				return found
			}
		}
		return nil
	}
	if to.Flags()&checker.TypeFlagsUnion != 0 {
		return walk.union(from, to)
	}
	if to.Flags()&checker.TypeFlagsIntersection != 0 {
		for _, member := range to.Types() {
			if found := walk.fits(from, member); found != nil {
				return found
			}
		}
		return nil
	}
	if lowering.isCallerPart(to) || to.Flags()&checker.TypeFlagsIndex != 0 {
		return walk.gives(from, to)
	}
	if lowering.unopenedPart(to) {
		if !lowering.holdsCallerPart(to) || walk.ownFields(from, to) {
			return nil
		}
		return &callerPart{source: from, target: to}
	}
	if to.Flags()&checker.TypeFlagsConditional != 0 {
		// The caller's type picks the branch, so a value has to fit both.
		return walk.branches(to, func(branch *checker.Type) *callerPart { return walk.fits(from, branch) })
	}
	if to.Flags()&checker.TypeFlagsObject == 0 {
		// A type parameter, which only its own values fill, or a type that waits on none.
		return nil
	}
	if from.Flags()&checker.TypeFlagsObject != 0 &&
		lowering.unopenedPart(from) &&
		!lowering.overKeys(from) &&
		lowering.holdsCallerPart(to) {
		// It lists no property to judge, so a slot's optional one would take what it holds unseen.
		return &callerPart{source: from, target: to}
	}
	if from.Flags()&checker.TypeFlagsInstantiable != 0 {
		// A type parameter's value, or an access's, seen as an object is one of its constraint.
		if constraint := lowering.checker.GetBaseConstraintOfType(from); constraint != nil && constraint != from {
			return walk.fits(constraint, to)
		}
		return &callerPart{source: from, target: to}
	}
	if from.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsNull|checker.TypeFlagsVoid) != 0 {
		// Nothing is read from undefined or null, so it gives no part. An implementation that may return one behind an
		// overload that promises an object is the overload rule's to judge.
		return nil
	}
	if from.Flags()&(checker.TypeFlagsObject|checker.TypeFlagsIntersection) == 0 {
		// A primitive's own members can fill a part: 'hello' is a { readonly length: T['v'] } to tsc.
		return &callerPart{source: from, target: to}
	}
	enteredFrom, leaveFrom := walk.givenNesting.enter(from)
	defer leaveFrom()
	enteredTo, leaveTo := walk.promisedNesting.enter(to)
	defer leaveTo()
	if !enteredFrom || !enteredTo {
		return &callerPart{source: from, target: to}
	}
	if libraryReference(to) {
		return walk.elements(from, to)
	}
	return walk.members(from, to)
}

// ownFields reports whether a value is a type parameter's own seen as some of its fields: from as a Pick<T, K>, where
// { [P in K]: T[P] } reads each P from the T it's given. The view writes into the same object, so it has to be readonly,
// or hold exactly T's own fields under T's own modifiers: through { [P in K]: T[P] | undefined } or a -readonly one a
// caller could write what the value can't hold (Compiler on #j21r0ss).
func (walk *callerPartWalk) ownFields(from, to *checker.Type) bool {
	if to.Flags()&checker.TypeFlagsObject == 0 {
		return false
	}
	whole := mappedTemplate(walk.lowering.checker, to)
	members := walk.lowering.definedMembers(whole)
	if len(members) != 1 || mappedModifiers(to)&mappedWritable != 0 {
		return false
	}
	template := members[0]
	if template.Flags()&checker.TypeFlagsIndexedAccess == 0 ||
		template.AsIndexedAccessType().ObjectType() != from ||
		template.AsIndexedAccessType().IndexType() != mappedParameter(walk.lowering.checker, to) {
		return false
	}
	return mappedModifiers(to)&mappedReadonly != 0 ||
		template == whole && mappedModifiersType(walk.lowering.checker, to) == from
}

// branches judges both types a conditional can turn out to be, or stops at one that opens into itself for ever.
func (walk *callerPartWalk) branches(
	conditional *checker.Type,
	judge func(branch *checker.Type) *callerPart,
) *callerPart {
	if walk.conditionals == typeNestingLimit {
		return &callerPart{source: conditional, target: conditional}
	}
	walk.conditionals++
	defer func() { walk.conditionals-- }()
	for _, branch := range conditionalBranches(walk.lowering.checker, conditional) {
		if found := judge(branch); found != nil {
			return found
		}
	}
	return nil
}

// union relates a value to a union slot. A member that takes the value as it is makes the slot's type true of it,
// whatever the other members promise.
func (walk *callerPartWalk) union(from, to *checker.Type) *callerPart {
	var last *callerPart
	for _, member := range to.Types() {
		if member != from && !walk.lowering.checker.IsTypeAssignableTo(from, member) {
			continue
		}
		found := walk.fits(from, member)
		if found == nil {
			return nil
		}
		last = found
	}
	if last == nil && from.Flags()&checker.TypeFlagsInstantiable != 0 {
		// A type parameter's value, or an access's, is one of its constraint, whichever members that has.
		if constraint := walk.lowering.checker.GetBaseConstraintOfType(from); constraint != nil && constraint != from {
			return walk.fits(constraint, to)
		}
	}
	if last == nil {
		// tsc took it by splitting a discriminated union, so no one member shows it.
		last = &callerPart{source: from, target: to}
	}
	return last
}

// gives relates a value to the caller's part itself, or to a keyof of the caller's type. Only the same part, one of a
// narrower type parameter or key, or a type parameter bounded by it, is shown to be the caller's, and for a keyof a key
// the bound requires. A keyof of the type parameter's own bound isn't: the bound may have an optional key the caller's
// type lacks.
func (walk *callerPartWalk) gives(from, to *checker.Type) *callerPart {
	lowering := walk.lowering
	switch {
	case from.Flags()&checker.TypeFlagsIntersection != 0:
		for _, member := range from.Types() {
			if walk.fits(member, to) == nil {
				return nil
			}
		}
	case from.Flags()&checker.TypeFlagsTypeParameter != 0:
		if constraint := lowering.checker.GetConstraintOfTypeParameter(from); constraint != nil {
			return walk.fits(constraint, to)
		}
	case from.Flags()&checker.TypeFlagsConditional != 0:
		return walk.branches(from, func(branch *checker.Type) *callerPart { return walk.fits(branch, to) })
	case to.Flags()&checker.TypeFlagsIndex != 0:
		if lowering.requiredKey(from, to.AsIndexType().Target()) {
			return nil
		}
	case lowering.isCallerPart(from):
		source, target := from.AsIndexedAccessType(), to.AsIndexedAccessType()
		if lowering.checker.IsTypeAssignableTo(source.IndexType(), target.IndexType()) &&
			lowering.checker.IsTypeAssignableTo(source.ObjectType(), target.ObjectType()) &&
			walk.fits(source.ObjectType(), target.ObjectType()) == nil {
			return nil
		}
	}
	return &callerPart{source: from, target: to}
}

// elements relates a value to a library generic's reference by their type arguments, each both ways where the slot
// can write it.
func (walk *callerPartWalk) elements(from, to *checker.Type) *callerPart {
	lowering := walk.lowering
	sources := []*checker.Type{from}
	if from.Flags()&checker.TypeFlagsIntersection != 0 {
		sources = from.Types()
	}
	contained := len(lowering.containers(to)) > 0
	for _, source := range sources {
		if !libraryReference(source) ||
			source.Target() != to.Target() &&
				!(contained && len(lowering.containers(source)) > 0 && lowering.sameContainer(source, to)) {
			continue
		}
		return walk.arguments(source, to, contained && lowering.mutableContainer(to))
	}
	if !lowering.holdsCallerPart(to) {
		// The value holds one somewhere of its own, a library method's of a class that extends Array, say, and the slot
		// neither promises nor takes any.
		return nil
	}
	// A thenable, an iterable or a value of another library type: nothing pairs what it holds with the slot's.
	return &callerPart{source: from, target: to}
}

// arguments relates two references' type arguments in order, an array's one standing for every later one.
func (walk *callerPartWalk) arguments(from, to *checker.Type, writable bool) *callerPart {
	given, promised := walk.lowering.checker.GetTypeArguments(from), walk.lowering.checker.GetTypeArguments(to)
	for index, argument := range given {
		if len(promised) == 0 || index >= len(promised) && checker.IsTupleType(to) {
			return &callerPart{source: from, target: to}
		}
		slot := promised[min(index, len(promised)-1)]
		if found := walk.fits(argument, slot); found != nil {
			return found
		}
		if writable {
			if found := walk.fits(slot, argument); found != nil {
				return found
			}
		}
	}
	return nil
}

// members relates a value to an object type by its signatures, its index signatures and its properties, a property
// both ways where the slot can write it.
func (walk *callerPartWalk) members(from, to *checker.Type) *callerPart {
	lowering := walk.lowering
	for _, kind := range []checker.SignatureKind{checker.SignatureKindCall, checker.SignatureKindConstruct} {
		given, promised := lowering.checker.GetSignaturesOfType(
			from,
			kind,
		), lowering.checker.GetSignaturesOfType(to, kind)
		if len(promised) == 0 || len(given) == 0 {
			continue
		}
		if len(given) == 1 {
			// One function seen as an overload set is called as each of them.
			for _, slot := range promised {
				if libraryGeneric(slot) {
					continue
				}
				if found := walk.signature(given[0], slot); found != nil {
					return found
				}
			}
			continue
		}
		if len(given) != len(promised) {
			// No one signature answers for an overload set.
			return &callerPart{source: from, target: to}
		}
		for index, slot := range promised {
			if len(promised) > 1 && (slot.Declaration() == nil || given[index].Declaration() != slot.Declaration()) {
				return &callerPart{source: from, target: to}
			}
			if libraryGeneric(slot) {
				continue
			}
			if found := walk.signature(given[index], slot); found != nil {
				return found
			}
		}
	}
	if found := walk.indexes(from, to); found != nil {
		return found
	}
	for _, viewed := range lowering.checker.GetPropertiesOfType(to) {
		inside := lowering.checker.GetPropertyOfType(from, viewed.Name())
		if inside == nil {
			continue
		}
		source, target := lowering.checker.GetTypeOfSymbol(inside), lowering.checker.GetTypeOfSymbol(viewed)
		if found := walk.fits(source, target); found != nil {
			return found
		}
		if viewed.Flags()&ast.SymbolFlagsMethod == 0 && !lowering.checker.IsReadonlySymbol(viewed) {
			if found := walk.fits(target, source); found != nil {
				return found
			}
		}
	}
	return nil
}

// indexes relates a value to a slot's index signatures: its own, both ways, and each property they can read.
func (walk *callerPartWalk) indexes(from, to *checker.Type) *callerPart {
	typeChecker := walk.lowering.checker
	for _, index := range typeChecker.GetIndexInfosOfType(to) {
		for _, inside := range typeChecker.GetIndexInfosOfType(from) {
			if found := walk.fits(inside.ValueType(), index.ValueType()); found != nil {
				return found
			}
			if found := walk.fits(index.ValueType(), inside.ValueType()); found != nil {
				return found
			}
		}
		for _, property := range typeChecker.GetPropertiesOfType(from) {
			if found := walk.fits(typeChecker.GetTypeOfSymbol(property), index.ValueType()); found != nil {
				return found
			}
		}
	}
	return nil
}

// signature relates a function to the one it's seen as: what the slot's caller hands each parameter, and what comes
// back. The function's own type parameters stand for the slot's, one for one where both are one declaration's, since
// each part of the result then names the same parameter, and otherwise as the checker infers them. Where a
// parameter's bound isn't the slot's, what the body is handed is widenedParameters' to judge.
func (walk *callerPartWalk) signature(from, to *checker.Signature) *callerPart {
	lowering := walk.lowering
	related, read := from, unmappedCallerPart
	own, seen := from.TypeParameters(), to.TypeParameters()
	if len(own) > 0 {
		if len(own) == len(seen) && from.Declaration() != nil && from.Declaration() == to.Declaration() {
			mapper := newTypeMapper(own, seen)
			read = func(part *checker.Type) *checker.Type { return instantiateType(lowering.checker, part, mapper) }
		} else {
			related = instantiateSignatureInContextOf(lowering.checker, from, to, nil, nil)
		}
	}
	if found := walk.parameters(related, to, read); found != nil {
		return found
	}
	return walk.fits(
		read(lowering.checker.GetReturnTypeOfSignature(related)),
		lowering.checker.GetReturnTypeOfSignature(to),
	)
}

// unmappedCallerPart reads a signature's part as it is, for a function with no type parameters to stand for others.
func unmappedCallerPart(part *checker.Type) *checker.Type {
	return part
}

// parameters relates each argument the slot's caller hands over to the parameter that takes it.
func (walk *callerPartWalk) parameters(
	from, to *checker.Signature,
	read func(part *checker.Type) *checker.Type,
) *callerPart {
	for position := range anyRelatedPositions(from, to) {
		if found := walk.fits(
			walk.lowering.callableParameterTypeAt(to, position),
			read(walk.lowering.callableParameterTypeAt(from, position)),
		); found != nil {
			return found
		}
	}
	return nil
}

// value is fits for a value as it's written: where its type doesn't show the caller's part, each part it's made of
// is judged against the slot's.
func (walk *callerPartWalk) value(written *ast.Node, promised *checker.Type) *callerPart {
	lowering := walk.lowering
	value, to := ast.SkipParentheses(written), withoutSubstitution(promised)
	found := walk.fits(lowering.checker.GetTypeAtLocation(value), to)
	if found == nil {
		return nil
	}
	if to.Flags()&checker.TypeFlagsConditional != 0 && !lowering.unopenedPart(to) {
		return walk.branches(to, func(branch *checker.Type) *callerPart { return walk.value(value, branch) })
	}
	switch value.Kind {
	case ast.KindSatisfiesExpression, ast.KindNonNullExpression:
		return walk.value(value.Expression(), to)
	case ast.KindConditionalExpression:
		conditional := value.AsConditionalExpression()
		return walk.both(conditional.WhenTrue, conditional.WhenFalse, to)
	case ast.KindBinaryExpression:
		binary := value.AsBinaryExpression()
		switch binary.OperatorToken.Kind {
		case ast.KindBarBarToken, ast.KindQuestionQuestionToken, ast.KindAmpersandAmpersandToken:
			return walk.both(binary.Left, binary.Right, to)
		case ast.KindCommaToken:
			return walk.value(binary.Right, to)
		}
	case ast.KindObjectLiteralExpression:
		if walk.defers &&
			to.Flags()&checker.TypeFlagsObject != 0 &&
			lowering.unopenedPart(to) &&
			lowering.overKeys(to) {
			walk.literals = append(walk.literals, callerPartLiteral{literal: value, slot: to})
			return nil
		}
		return walk.literal(value, to, found)
	case ast.KindArrayLiteralExpression:
		return walk.array(value, to, found)
	case ast.KindArrowFunction, ast.KindFunctionExpression:
		return walk.function(value, to, found)
	case ast.KindPropertyAccessExpression, ast.KindElementAccessExpression:
		if part := lowering.callerPartRead(value); part != nil && walk.fits(part, to) == nil {
			return nil
		}
	case ast.KindIdentifier:
		if initializer := lowering.constInitializer(value); initializer != nil && !walk.reading[initializer] {
			walk.reading[initializer] = true
			defer delete(walk.reading, initializer)
			if walk.value(initializer, to) == nil {
				return nil
			}
		}
	}
	return found
}

// both judges two values either of which is the one that goes into the slot.
func (walk *callerPartWalk) both(first, second *ast.Node, to *checker.Type) *callerPart {
	if found := walk.value(first, to); found != nil {
		return found
	}
	return walk.value(second, to)
}

// literal judges an object literal member by member against the slot's, or as whole where a member can't be paired.
func (walk *callerPartWalk) literal(literal *ast.Node, to *checker.Type, whole *callerPart) *callerPart {
	lowering := walk.lowering
	if to.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range to.Types() {
			if member.Flags()&checker.TypeFlagsObject != 0 &&
				lowering.checker.IsTypeAssignableTo(lowering.checker.GetTypeAtLocation(literal), member) &&
				walk.value(literal, member) == nil {
				return nil
			}
		}
		return whole
	}
	if to.Flags()&(checker.TypeFlagsObject|checker.TypeFlagsIntersection) == 0 ||
		libraryReference(to) ||
		lowering.unopenedPart(to) ||
		len(lowering.checker.GetIndexInfosOfType(to)) > 0 {
		return whole
	}
	for _, property := range literal.AsObjectLiteralExpression().Properties.Nodes {
		if property.Kind == ast.KindSpreadAssignment {
			if found := walk.spread(lowering.checker.GetTypeAtLocation(property.Expression()), to); found != nil {
				return found
			}
			continue
		}
		name := property.Name()
		if name == nil || !ast.IsIdentifier(name) && !ast.IsStringLiteral(name) && !ast.IsNumericLiteral(name) {
			return whole
		}
		viewed := lowering.checker.GetPropertyOfType(to, name.Text())
		if viewed == nil {
			continue
		}
		slot := lowering.checker.GetTypeOfSymbol(viewed)
		var found *callerPart
		switch property.Kind {
		case ast.KindPropertyAssignment:
			found = walk.value(property.AsPropertyAssignment().Initializer, slot)
		case ast.KindShorthandPropertyAssignment:
			found = walk.value(name, slot)
		case ast.KindMethodDeclaration:
			if found = walk.fits(lowering.checker.GetTypeAtLocation(property), slot); found != nil {
				found = walk.function(property, slot, found)
			}
		default:
			return whole
		}
		if found != nil {
			return found
		}
	}
	return nil
}

// spread judges each field a spread copies into a literal against the slot's, one a later member writes over too.
func (walk *callerPartWalk) spread(spread, to *checker.Type) *callerPart {
	lowering := walk.lowering
	for _, viewed := range lowering.checker.GetPropertiesOfType(to) {
		given := lowering.callerPartNamed(spread, viewed.Name())
		if given == nil {
			inside := lowering.checker.GetPropertyOfType(spread, viewed.Name())
			if inside == nil {
				continue
			}
			given = lowering.checker.GetTypeOfSymbol(inside)
		}
		if found := walk.fits(given, lowering.checker.GetTypeOfSymbol(viewed)); found != nil {
			return found
		}
	}
	return nil
}

// array judges an array literal element by element against the slot's, or as whole where one can't be paired.
func (walk *callerPartWalk) array(literal *ast.Node, to *checker.Type, whole *callerPart) *callerPart {
	lowering := walk.lowering
	members := lowering.definedMembers(to)
	if len(members) != 1 || !libraryReference(members[0]) || len(lowering.containers(members[0])) != 1 {
		return whole
	}
	promised := lowering.checker.GetTypeArguments(members[0])
	for index, element := range literal.AsArrayLiteralExpression().Elements.Nodes {
		if element.Kind == ast.KindSpreadElement ||
			element.Kind == ast.KindOmittedExpression ||
			len(promised) == 0 ||
			index >= len(promised) && checker.IsTupleType(members[0]) {
			return whole
		}
		if found := walk.value(element, promised[min(index, len(promised)-1)]); found != nil {
			return found
		}
	}
	return nil
}

// function judges a function written for its slot by each value it returns, and its parameters by their types, or as
// whole where its result isn't what its return statements give.
func (walk *callerPartWalk) function(function *ast.Node, to *checker.Type, whole *callerPart) *callerPart {
	lowering := walk.lowering
	members := lowering.definedMembers(to)
	if len(members) != 1 || generatorDeclaration(function) || len(function.TypeParameters()) > 0 {
		return whole
	}
	slots := lowering.checker.GetSignaturesOfType(members[0], checker.SignatureKindCall)
	results := siteResults(function)
	if len(slots) != 1 || len(results) == 0 {
		return whole
	}
	own := lowering.checker.GetSignatureFromDeclaration(function)
	if found := walk.parameters(own, slots[0], unmappedCallerPart); found != nil {
		return found
	}
	result := lowering.checker.GetReturnTypeOfSignature(slots[0])
	if ast.HasSyntacticModifier(function, ast.ModifierFlagsAsync) {
		if result = lowering.checker.GetAwaitedType(result); result == nil {
			return whole
		}
	}
	for _, returned := range results {
		if found := walk.value(returned, result); found != nil {
			return found
		}
	}
	return nil
}
