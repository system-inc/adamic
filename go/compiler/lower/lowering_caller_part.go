package lower

import (
	_ "unsafe"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/load"
)

// A caller's part is T[K] with T a type parameter: what the caller's own type argument holds at K, which no body
// knows. tsc takes any value of T's constraint at K into it (relater.go, "S is related to C, where C is the base
// constraint of T[K] for writing"), so a body handed `T extends { readonly v: string | number }` can put 4660 where
// a caller that bound T to { readonly v: string } reads a string, and native read address 4660 as one (#sh592b6).
// Adamic refuses it: a caller's part is given only by the same type parameter's own value
// (Adamic.md#classes.generic-body-proof). That holds in a body that declares T, and in a function written for, or
// handed to, a slot whose signature declares it.
//
// The question can't be tsc's assignability, which is what lets it through, so callerPartWalk relates the parts of
// a value's type to its slot's by itself. It's asked at every place a value goes into a slot, beside
// refuseWidening, and only where one of the two types holds a caller's part (holdsCallerPart).
//
// tsc types from.v as the constraint's string | number and never as T['v'], so by type an honest body and a lying
// one look alike. Where the types alone don't fit, the value is read as it's written (value): a field read of a T,
// under its own name, is the caller's part.

// callerPart is a value that isn't shown to be the caller's: source, where target is promised.
type callerPart struct {
	source, target *checker.Type
}

// Unsafe: this declaration is getIndexedAccessType's own signature in the checker go.work pins, its receiver first.
//
//go:linkname indexedAccessType github.com/microsoft/TypeScript/tsc/internal/checker.(*Checker).getIndexedAccessType
func indexedAccessType(receiver *checker.Checker, object, index *checker.Type) *checker.Type

// isCallerPart reports whether a type is T[K] over a type parameter. An access over a known object, Known[K] with K
// a type parameter, isn't one: tsc takes a value into it only when it fits every field K can name.
func (lowering *lowering) isCallerPart(proven *checker.Type) bool {
	return proven.Flags()&checker.TypeFlagsIndexedAccess != 0 &&
		couldContainTypeVariables(lowering.checker, proven.AsIndexedAccessType().ObjectType())
}

// libraryReference reports whether a type is a library generic's reference, Promise<T> or Map<K, V>, which is
// related by its type arguments and never by the library's own members.
func libraryReference(proven *checker.Type) bool {
	if proven.Flags()&checker.TypeFlagsObject == 0 || proven.ObjectFlags()&checker.ObjectFlagsReference == 0 {
		return false
	}
	if checker.IsTupleType(proven) {
		return true
	}
	symbol := proven.Symbol()
	return symbol != nil &&
		len(symbol.Declarations()) > 0 &&
		load.IsLibrary(ast.GetSourceFileOfNode(symbol.Declarations()[0]))
}

// libraryGeneric reports whether a signature is a library's own generic method's, Array's flat, say. A part of its own
// type parameters is the library's to keep, in a body the runtime implements, and no program's value fills it.
func libraryGeneric(signature *checker.Signature) bool {
	return len(signature.TypeParameters()) > 0 &&
		signature.Declaration() != nil &&
		load.IsLibrary(ast.GetSourceFileOfNode(signature.Declaration()))
}

// holdsCallerPart reports whether a value of a type can hand over, or be handed, a caller's part, at any depth. The
// answer is kept for every type a walk that found none went through, since each reaches only what the walk did.
func (lowering *lowering) holdsCallerPart(proven *checker.Type) bool {
	search := callerPartSearch{lowering: lowering, seen: map[*checker.Type]bool{}, whole: true}
	found := search.holds(proven)
	if lowering.callerPartHolders == nil {
		lowering.callerPartHolders = map[*checker.Type]bool{}
	}
	if found {
		lowering.callerPartHolders[proven] = true
	} else if search.whole {
		for part := range search.seen {
			lowering.callerPartHolders[part] = false
		}
	}
	return found
}

// callerPartSearch is one holdsCallerPart walk. whole is whether it went into every type it met.
type callerPartSearch struct {
	lowering *lowering
	seen     map[*checker.Type]bool
	nesting  typeNesting
	whole    bool
}

func (search *callerPartSearch) holds(part *checker.Type) bool {
	if part == nil || search.seen[part] {
		return false
	}
	if known, asked := search.lowering.callerPartHolders[part]; asked {
		return known
	}
	search.seen[part] = true
	switch {
	case part.Flags()&checker.TypeFlagsUnionOrIntersection != 0:
		return search.any(part.Types())
	case part.Flags()&checker.TypeFlagsIndexedAccess != 0:
		return search.lowering.isCallerPart(part)
	case part.Flags()&checker.TypeFlagsObject == 0:
		return false
	}
	entered, leave := search.nesting.enter(part)
	defer leave()
	if !entered {
		// A generic that instantiates itself deeper holds, below here, what its levels above do.
		search.whole = false
		return false
	}
	if libraryReference(part) {
		return search.any(search.lowering.checker.GetTypeArguments(part))
	}
	return search.members(part)
}

func (search *callerPartSearch) any(parts []*checker.Type) bool {
	for _, part := range parts {
		if search.holds(part) {
			return true
		}
	}
	return false
}

// members searches an object type's signatures, index signatures and properties.
func (search *callerPartSearch) members(part *checker.Type) bool {
	typeChecker := search.lowering.checker
	for _, kind := range []checker.SignatureKind{checker.SignatureKindCall, checker.SignatureKindConstruct} {
		for _, signature := range typeChecker.GetSignaturesOfType(part, kind) {
			if libraryGeneric(signature) {
				continue
			}
			if search.holds(typeChecker.GetReturnTypeOfSignature(signature)) {
				return true
			}
			for _, parameter := range signature.Parameters() {
				if search.holds(typeChecker.GetTypeOfSymbol(parameter)) {
					return true
				}
			}
		}
	}
	for _, index := range typeChecker.GetIndexInfosOfType(part) {
		if search.holds(index.ValueType()) {
			return true
		}
	}
	for _, property := range typeChecker.GetPropertiesOfType(part) {
		if search.holds(typeChecker.GetTypeOfSymbol(property)) {
			return true
		}
	}
	return false
}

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
	// reading are the names whose initializers value is reading, so a const made from itself ends.
	reading map[*ast.Node]bool
}

func (lowering *lowering) newCallerPartWalk() *callerPartWalk {
	return &callerPartWalk{
		lowering: lowering,
		passed:   map[[2]*checker.Type]bool{},
		reading:  map[*ast.Node]bool{},
	}
}

// fits finds a caller's part a slot of type to promises that a value of type from isn't shown to give, or one from
// promises that the slot can write otherwise, or returns nil.
func (walk *callerPartWalk) fits(from, to *checker.Type) *callerPart {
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
	if lowering.isCallerPart(to) {
		return walk.gives(from, to)
	}
	if to.Flags()&checker.TypeFlagsObject == 0 {
		// tsc takes only a type parameter's own values into it, and a conditional, a keyof and a template hold no
		// caller's part to give.
		return nil
	}
	if from.Flags()&checker.TypeFlagsInstantiable != 0 {
		// A type parameter's value, or an access's, seen as an object is one of its constraint.
		if constraint := lowering.checker.GetBaseConstraintOfType(from); constraint != nil && constraint != from {
			return walk.fits(constraint, to)
		}
		return &callerPart{source: from, target: to}
	}
	if from.Flags()&(checker.TypeFlagsObject|checker.TypeFlagsIntersection) == 0 {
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

// gives relates a value to the caller's part itself. Only the same part, one of a narrower type parameter or key,
// or a type parameter bounded by it, is shown to be the caller's.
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
	read := unmappedCallerPart
	own, seen := from.TypeParameters(), to.TypeParameters()
	if len(own) > 0 {
		if len(own) == len(seen) && from.Declaration() != nil && from.Declaration() == to.Declaration() {
			mapper := newTypeMapper(own, seen)
			read = func(part *checker.Type) *checker.Type { return instantiateType(lowering.checker, part, mapper) }
		} else {
			from = instantiateSignatureInContextOf(lowering.checker, from, to, nil, nil)
		}
	}
	if found := walk.parameters(from, to, read); found != nil {
		return found
	}
	return walk.fits(
		read(lowering.checker.GetReturnTypeOfSignature(from)),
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
func (walk *callerPartWalk) value(written *ast.Node, to *checker.Type) *callerPart {
	lowering := walk.lowering
	value := ast.SkipParentheses(written)
	found := walk.fits(lowering.checker.GetTypeAtLocation(value), to)
	if found == nil {
		return nil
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

// callerPartRead is the caller's part a field read of a type parameter's value gives, T['v'] for from.v and
// from['v'], or nil for any other read. The field can't have been written since: a field of a T that a body can write
// is invariant, so nothing binds a narrower type to it (constraintRelationRefusal).
func (lowering *lowering) callerPartRead(read *ast.Node) *checker.Type {
	if lowering.inOptionalChain(read) {
		return nil
	}
	name := ""
	if read.Kind == ast.KindPropertyAccessExpression {
		if !ast.IsIdentifier(read.Name()) {
			return nil
		}
		name = read.Name().Text()
	} else {
		key := ast.SkipParentheses(read.AsElementAccessExpression().ArgumentExpression)
		if !ast.IsStringLiteral(key) {
			return nil
		}
		name = key.Text()
	}
	return lowering.callerPartNamed(lowering.checker.GetTypeAtLocation(read.Expression()), name)
}

// callerPartNamed is an object's type at a name, where the object is a type parameter's value, or nil.
func (lowering *lowering) callerPartNamed(object *checker.Type, name string) *checker.Type {
	if object == nil || object.Flags()&(checker.TypeFlagsTypeParameter|checker.TypeFlagsIndexedAccess) == 0 {
		return nil
	}
	constraint := lowering.checker.GetBaseConstraintOfType(object)
	if constraint == nil || lowering.checker.GetPropertyOfType(constraint, name) == nil {
		return nil
	}
	return indexedAccessType(lowering.checker, object, lowering.checker.GetStringLiteralType(name))
}

// constInitializer is what a const with no type of its own was made from, or nil: const made = from.v is from.v.
func (lowering *lowering) constInitializer(name *ast.Node) *ast.Node {
	symbol := lowering.valueSymbol(name)
	if symbol == nil || len(symbol.Declarations()) != 1 {
		return nil
	}
	declared := symbol.Declarations()[0]
	if declared.Kind != ast.KindVariableDeclaration ||
		!ast.IsIdentifier(declared.Name()) ||
		declared.Type() != nil ||
		declared.Parent.Flags&ast.NodeFlagsConst == 0 {
		return nil
	}
	return declared.Initializer()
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

// callerPartRefusal judges each place a value goes into a slot, and a class against the one it extends. A cast to a
// caller's part isn't judged here: the cast rules judge it at each instance, by what the part is there.
func (lowering *lowering) callerPartRefusal(node *ast.Node) error {
	switch node.Kind {
	case ast.KindClassDeclaration:
		return lowering.callerPartOverride(node)
	case ast.KindFunctionDeclaration, ast.KindMethodDeclaration:
		if node.Body() == nil {
			return lowering.callerPartOverload(node)
		}
	case ast.KindSatisfiesExpression:
		satisfies := node.AsSatisfiesExpression()
		if satisfiesError := lowering.callerPartStop(
			satisfies.Expression,
			lowering.checker.GetTypeAtLocation(satisfies.Type),
		); satisfiesError != nil {
			return satisfiesError
		}
	case ast.KindPrefixUnaryExpression, ast.KindPostfixUnaryExpression:
		if countError := lowering.callerPartCount(node); countError != nil {
			return countError
		}
	case ast.KindBinaryExpression:
		if binary := node.AsBinaryExpression(); ast.IsAssignmentOperator(binary.OperatorToken.Kind) &&
			binary.OperatorToken.Kind != ast.KindEqualsToken &&
			!logicalAssignment(binary.OperatorToken.Kind) {
			if madeError := lowering.callerPartMade(
				node,
				lowering.checker.GetTypeAtLocation(binary.Left),
			); madeError != nil {
				return madeError
			}
		}
	}
	if node.Kind == ast.KindSpreadElement {
		return lowering.callerPartSpreadArgument(node)
	}
	if node.Kind == ast.KindParenthesizedExpression || !lowering.isExpression(node) {
		return nil
	}
	if pattern := destructuringTarget(node); pattern != nil {
		return lowering.callerPartPattern(node, pattern)
	}
	if !viewSite(node) && !(node.Parent != nil && node.Parent.Kind == ast.KindYieldExpression) {
		return nil
	}
	return lowering.callerPartStop(node, lowering.slotType(node))
}

func init() { refusalRules.register(3370, "callerPartRefusal", (*lowering).callerPartRefusal) }

// callerPartSpreadArgument judges a call's spread argument by what it spreads. The caller's own list handed whole to a
// rest parameter of its type, f(...args) with args: T, is the caller's. A spread in an array literal is judged with
// the literal.
func (lowering *lowering) callerPartSpreadArgument(spread *ast.Node) error {
	call := spread.Parent
	if call.Kind != ast.KindCallExpression && call.Kind != ast.KindNewExpression {
		return nil
	}
	list, slot := lowering.checker.GetTypeAtLocation(spread.Expression()), lowering.slotType(spread)
	if slot == nil {
		return nil
	}
	if signature := lowering.checker.GetResolvedSignature(call); signature != nil && signature.HasRestParameter() {
		parameters := signature.Parameters()
		if lowering.checker.GetTypeOfSymbol(parameters[len(parameters)-1]) == list {
			return nil
		}
	}
	given := []*checker.Type{lowering.checker.GetTypeAtLocation(spread)}
	if libraryReference(list) && len(lowering.containers(list)) > 0 {
		given = lowering.checker.GetTypeArguments(list)
	}
	for _, element := range given {
		if found := lowering.newCallerPartWalk().fits(element, slot); found != nil {
			return lowering.callerPartRefused(spread, found)
		}
	}
	return nil
}

// callerPartOverride judges a class's instances as the class it extends sees them.
func (lowering *lowering) callerPartOverride(class *ast.Node) error {
	if class.Name() == nil {
		return nil
	}
	own := lowering.checker.GetTypeAtLocation(class.Name())
	for _, base := range lowering.classBases(own) {
		if found := lowering.newCallerPartWalk().fits(own, base); found != nil {
			return lowering.callerPartRefused(class, found)
		}
	}
	return nil
}

// callerPartOverload judges an overload against the implementation behind it, which tsc relates either way round: the
// implementation's result is what every call of the overload gets.
func (lowering *lowering) callerPartOverload(overload *ast.Node) error {
	if overload.Name() == nil {
		return nil
	}
	symbol := lowering.symbol(overload.Name())
	if symbol == nil {
		return nil
	}
	for _, implementation := range symbol.Declarations() {
		if implementation.Kind != overload.Kind || implementation.Body() == nil {
			continue
		}
		if found := lowering.newCallerPartWalk().signature(
			lowering.checker.GetSignatureFromDeclaration(implementation),
			lowering.checker.GetSignatureFromDeclaration(overload),
		); found != nil {
			return lowering.callerPartRefused(overload, found)
		}
	}
	return nil
}

// callerPartSpread stops a literal that spreads a type parameter's value and writes over a field of it with
// something the caller's type can't hold there. tsc types { ...from, v: 4660 } as T & { v: number }, which it takes
// as a T, so a caller that bound T to { readonly v: string } would read 4660 as one. It's asked of each instance,
// whose type argument says what the field holds, so a field the caller's type doesn't have, or has as wide as what's
// written, lowers as it did. The caller's own value written back (v: from.v) fits by what it's read from.
func (lowering *lowering) callerPartSpread(literal *ast.Node) error {
	if lowering.typeMapper == nil {
		return nil
	}
	var spread, caller *checker.Type
	for _, property := range literal.AsObjectLiteralExpression().Properties.Nodes {
		if property.Kind == ast.KindSpreadAssignment {
			spread = lowering.checker.GetTypeAtLocation(property.Expression())
			caller = nil
			if couldContainTypeVariables(lowering.checker, spread) {
				caller = lowering.concrete(spread)
			}
			continue
		}
		name, known := lowering.methodName(property)
		if caller == nil || !known {
			continue
		}
		held := lowering.checker.GetPropertyOfType(caller, name)
		if held == nil {
			continue
		}
		written := property
		if property.Kind == ast.KindPropertyAssignment {
			written = property.AsPropertyAssignment().Initializer
		} else if property.Kind == ast.KindShorthandPropertyAssignment {
			written = property.Name()
		}
		given, promised := lowering.concrete(
			lowering.checker.GetTypeAtLocation(written),
		), lowering.checker.GetTypeOfSymbol(held)
		if lowering.checker.IsTypeAssignableTo(given, promised) {
			continue
		}
		if part := lowering.callerPartNamed(spread, name); part != nil && ast.IsExpression(written) &&
			lowering.newCallerPartWalk().value(written, part) == nil {
			continue
		}
		return lowering.notYet(property, "a field "+
			name+
			" of type "+
			lowering.checker.TypeToString(given)+
			" written over a "+
			lowering.checker.TypeToString(spread)+
			"'s own, which this caller's type holds as "+
			lowering.checker.TypeToString(promised))
	}
	return nil
}

// callerPartCount judges ++ and --, which store a number they made.
func (lowering *lowering) callerPartCount(node *ast.Node) error {
	var operand *ast.Node
	var operator ast.Kind
	if node.Kind == ast.KindPrefixUnaryExpression {
		operand, operator = node.AsPrefixUnaryExpression().Operand, node.AsPrefixUnaryExpression().Operator
	} else {
		operand, operator = node.AsPostfixUnaryExpression().Operand, node.AsPostfixUnaryExpression().Operator
	}
	if operator != ast.KindPlusPlusToken && operator != ast.KindMinusMinusToken {
		return nil
	}
	return lowering.callerPartMade(node, lowering.checker.GetTypeAtLocation(operand))
}

// callerPartMade judges a new value, one an operator made, against the slot it's stored into.
func (lowering *lowering) callerPartMade(made *ast.Node, slot *checker.Type) error {
	if found := lowering.newCallerPartWalk().fits(lowering.checker.GetTypeAtLocation(made), slot); found != nil {
		return lowering.callerPartRefused(made, found)
	}
	return nil
}

// callerPartPattern judges [a, b] = value and { a, b: c } = value: each part of the value against the target it's
// stored into, or the whole value against the whole pattern where the parts can't be paired.
func (lowering *lowering) callerPartPattern(value, pattern *ast.Node) error {
	own := lowering.checker.GetTypeAtLocation(value)
	if pattern.Kind == ast.KindArrayLiteralExpression {
		elements := lowering.checker.GetTypeArguments(own)
		for index, target := range pattern.AsArrayLiteralExpression().Elements.Nodes {
			if target.Kind == ast.KindOmittedExpression {
				continue
			}
			given := own
			if checker.IsTupleType(own) && index < len(elements) {
				given = elements[index]
			} else if len(elements) == 1 {
				given = elements[0]
			}
			if found := lowering.newCallerPartWalk().fits(
				given,
				lowering.checker.GetTypeAtLocation(target),
			); found != nil {
				return lowering.callerPartRefused(target, found)
			}
		}
		return nil
	}
	fields, readable := lowering.patternFields(own, pattern)
	if !readable {
		return lowering.callerPartMade(value, lowering.checker.GetTypeAtLocation(pattern))
	}
	for _, field := range fields {
		if found := lowering.newCallerPartWalk().fits(field.source, field.targetType); found != nil {
			return lowering.callerPartRefused(field.target, found)
		}
		if field.defaultValue == nil {
			continue
		}
		if defaultError := lowering.callerPartStop(field.defaultValue, field.targetType); defaultError != nil {
			return defaultError
		}
	}
	return nil
}

// callerPartStop judges one written value against its slot.
func (lowering *lowering) callerPartStop(value *ast.Node, slot *checker.Type) error {
	if slot == nil {
		return nil
	}
	if found := lowering.newCallerPartWalk().value(value, slot); found != nil {
		return lowering.callerPartRefused(value, found)
	}
	return nil
}

// callerPartRefused is the stop. A value typed as wide as the constraint may be the caller's own, read somewhere the
// walk doesn't follow, so it's not yet; anything narrower is one the body made, and is refused.
func (lowering *lowering) callerPartRefused(node *ast.Node, found *callerPart) error {
	source, target := lowering.checker.TypeToString(found.source), lowering.checker.TypeToString(found.target)
	if found.target.Flags()&checker.TypeFlagsIndexedAccess != 0 {
		if constraint := lowering.checker.GetBaseConstraintOfType(found.target); constraint != nil &&
			lowering.checker.IsTypeAssignableTo(constraint, found.source) {
			return lowering.notYet(node, "a value of type "+
				source+
				" given as "+
				target+
				", a part of the caller's type argument, where nothing shows it's the caller's own")
		}
	}
	return &Refused{
		Where: lowering.stopWhere(stopSite{node: node, function: -1, statement: -1}),
		What: "a value of type " +
			source +
			" given as " +
			target +
			", a part of the caller's type argument, which may hold something narrower",
		Fix: "give back the caller's own value (from.v where T['v'] is promised), or promise the type that's made here (adamic/no-indexed-access-write)",
	}
}
