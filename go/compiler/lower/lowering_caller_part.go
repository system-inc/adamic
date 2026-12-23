package lower

import (
	"slices"
	"strconv"
	_ "unsafe"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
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

// Unsafe: this declaration is getTrueTypeFromConditionalType's own signature in the checker go.work pins, its receiver
// first.
//
//go:linkname conditionalTrue github.com/microsoft/TypeScript/tsc/internal/checker.(*Checker).getTrueTypeFromConditionalType
func conditionalTrue(receiver *checker.Checker, conditional *checker.Type) *checker.Type

// Unsafe: this declaration is getFalseTypeFromConditionalType's own signature in the checker go.work pins, its receiver
// first.
//
//go:linkname conditionalFalse github.com/microsoft/TypeScript/tsc/internal/checker.(*Checker).getFalseTypeFromConditionalType
func conditionalFalse(receiver *checker.Checker, conditional *checker.Type) *checker.Type

// Unsafe: this declaration is getConstraintTypeFromMappedType's own signature in the checker go.work pins, its receiver
// first.
//
//go:linkname mappedKeys github.com/microsoft/TypeScript/tsc/internal/checker.(*Checker).getConstraintTypeFromMappedType
func mappedKeys(receiver *checker.Checker, mapped *checker.Type) *checker.Type

// Unsafe: this declaration is getTemplateTypeFromMappedType's own signature in the checker go.work pins, its receiver
// first.
//
//go:linkname mappedTemplate github.com/microsoft/TypeScript/tsc/internal/checker.(*Checker).getTemplateTypeFromMappedType
func mappedTemplate(receiver *checker.Checker, mapped *checker.Type) *checker.Type

// Unsafe: this declaration is getTypeParameterFromMappedType's own signature in the checker go.work pins, its receiver
// first.
//
//go:linkname mappedParameter github.com/microsoft/TypeScript/tsc/internal/checker.(*Checker).getTypeParameterFromMappedType
func mappedParameter(receiver *checker.Checker, mapped *checker.Type) *checker.Type

// Unsafe: this declaration is isDistributionDependent's own signature in the checker go.work pins, its receiver first.
//
//go:linkname distributionDependent github.com/microsoft/TypeScript/tsc/internal/checker.(*Checker).isDistributionDependent
func distributionDependent(receiver *checker.Checker, root *checker.ConditionalRoot) bool

// Unsafe: this declaration is getModifiersTypeFromMappedType's own signature in the checker go.work pins, its receiver
// first.
//
//go:linkname mappedModifiersType github.com/microsoft/TypeScript/tsc/internal/checker.(*Checker).getModifiersTypeFromMappedType
func mappedModifiersType(receiver *checker.Checker, mapped *checker.Type) *checker.Type

// Unsafe: this declaration is getMappedTypeModifiers' own signature in the checker go.work pins, whose result type is
// the uint32 this names.
//
//go:linkname mappedModifiers github.com/microsoft/TypeScript/tsc/internal/checker.getMappedTypeModifiers
func mappedModifiers(mapped *checker.Type) uint32

// mappedReadonly and mappedWritable are the checker's MappedTypeModifiersIncludeReadonly and ExcludeReadonly, a mapped
// type written `readonly [P in K]` and one written `-readonly [P in K]`.
const (
	mappedReadonly = 1 << 0
	mappedWritable = 1 << 1
)

// mayBeNever reports whether a conditional has a third outcome beside its branches, and tsc lets a value into it. One
// that distributes over its check type is never where that's bound to never, so `T extends string ? number : number`
// takes 4660, and the caller reads it as anything (Adamic on #sh592b6). tsc itself keeps every value out of one that
// infers, or whose branches name the type it distributes over.
func mayBeNever(receiver *checker.Checker, conditional *checker.Type) bool {
	root := conditional.AsConditionalType().Root()
	return root.IsDistributive() && len(root.InferTypeParameters()) == 0 && !distributionDependent(receiver, root)
}

// conditionalBranches are the two types a conditional still waiting on a type parameter can turn out to be.
func conditionalBranches(receiver *checker.Checker, conditional *checker.Type) []*checker.Type {
	return []*checker.Type{conditionalTrue(receiver, conditional), conditionalFalse(receiver, conditional)}
}

// withoutSubstitution is the type a substitution stands for: NoInfer<T['v']> is a T['v'], and so is the T['v'] a
// conditional's true branch narrows.
func withoutSubstitution(proven *checker.Type) *checker.Type {
	opened := proven
	for opened != nil && opened.Flags()&checker.TypeFlagsSubstitution != 0 {
		opened = opened.AsSubstitutionType().BaseType()
	}
	return opened
}

// openedParts are the types waiting on a type parameter that the walk opens, or judges by a rule of their own. Any
// other is an unopenedPart.
const openedParts = checker.TypeFlagsTypeParameter |
	checker.TypeFlagsIndexedAccess |
	checker.TypeFlagsIndex |
	checker.TypeFlagsConditional |
	checker.TypeFlagsSubstitution

// unopenedPart reports whether a type waits on a type parameter in a way the walk can't read, so that only the same
// type is shown to fill it: a template over one, say, a mapped type over a parameter's keys, or a conditional that may
// be never. { [P in K]: T[P] } lists no property, and one over keyof T isn't even an object for every T: tsc makes
// Partial<string> string, so a {} given as a Partial<T> may be read as one (Adamic on #sh592b6).
func (lowering *lowering) unopenedPart(proven *checker.Type) bool {
	if proven.Flags()&checker.TypeFlagsObject != 0 {
		return proven.ObjectFlags()&checker.ObjectFlagsMapped != 0 && allocationGeneric(lowering.checker, proven)
	}
	if proven.Flags()&checker.TypeFlagsConditional != 0 {
		return mayBeNever(lowering.checker, proven)
	}
	return proven.Flags()&openedParts == 0 && waitsOnParameter(proven)
}

// waitsOnParameter reports whether a type that isn't an object holds a type parameter still to be bound. `a${string}`
// and Uppercase<string> are as finished as string is.
func waitsOnParameter(proven *checker.Type) bool {
	switch {
	case proven.Flags()&checker.TypeFlagsUnionOrIntersection != 0:
		return slices.ContainsFunc(proven.Types(), waitsOnParameter)
	case proven.Flags()&checker.TypeFlagsTemplateLiteral != 0:
		return slices.ContainsFunc(proven.AsTemplateLiteralType().Types(), waitsOnParameter)
	case proven.Flags()&checker.TypeFlagsStringMapping != 0:
		return waitsOnParameter(proven.AsStringMappingType().Target())
	}
	return proven.Flags()&checker.TypeFlagsInstantiable != 0
}

// overKeys reports whether a mapped type is over a keyof, so it takes the shape of the type it maps: a primitive's or
// an array's as much as an object's.
func (lowering *lowering) overKeys(mapped *checker.Type) bool {
	return mappedKeys(lowering.checker, mapped).Flags()&checker.TypeFlagsIndex != 0
}

// requiredKey reports whether a literal type names a property every value of a type must have. A key that's a required
// field of a type parameter's bound is a key of every caller's type; one an index signature or an optional field
// allows may not be (Adamic on #rfxcgpf: 4660 given as keyof T). Nor may a name that reads as a number: a field
// declared 0 has the key 0 and one declared '0' the key '0', and either fits the other's bound.
func (lowering *lowering) requiredKey(key, of *checker.Type) bool {
	name, isName := literalKeyName(key)
	constraint := lowering.checker.GetBaseConstraintOfType(of)
	if _, notNumber := strconv.ParseFloat(name, 64); !isName || constraint == nil || notNumber == nil {
		return false
	}
	property := lowering.checker.GetPropertyOfType(constraint, name)
	return property != nil && property.Flags()&ast.SymbolFlagsOptional == 0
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

// libraryGeneric reports whether a signature is a library's own generic method's, Array's flat or Node's setTimeout,
// say. A part of its own type parameters is the library's to keep, in a body the runtime implements, and no program's
// value fills it.
func libraryGeneric(signature *checker.Signature) bool {
	return len(signature.TypeParameters()) > 0 &&
		signature.Declaration() != nil &&
		(load.IsLibrary(ast.GetSourceFileOfNode(signature.Declaration())) ||
			load.IsNodeLibrary(ast.GetSourceFileOfNode(signature.Declaration())))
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
	if signature := lowering.checker.GetResolvedSignature(
		call,
	); signature != nil && signature.HasRestParameter() && !lowering.slotSet(spread) {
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
// implementation's result is what every call of the overload gets. A result promised as an Extract by kind is left to
// the overload rules: tsc never takes the implementation's for it, so they check it at each call, or refuse it
// (overloadKindExtract).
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
		given := lowering.checker.GetSignatureFromDeclaration(implementation)
		promised := lowering.checker.GetSignatureFromDeclaration(overload)
		walk := lowering.newCallerPartWalk()
		var found *callerPart
		if _, _, byKind := lowering.overloadKindExtractArms(
			lowering.checker.GetReturnTypeOfSignature(promised),
		); byKind && len(given.TypeParameters()) == 0 {
			found = walk.parameters(given, promised, unmappedCallerPart)
		} else {
			found = walk.signature(given, promised)
		}
		if found != nil {
			return lowering.callerPartRefused(overload, found)
		}
	}
	return nil
}

// callerPartSpread stops a literal that spreads a type parameter's value and writes over a field of it with
// something the caller's type can't hold there. tsc types { ...from, v: 4660 } as T & { v: number }, which it takes
// as a T, so a caller that bound T to { readonly v: string } would read 4660 as one. It's asked of each instance,
// whose type argument says what the field holds, so a field the caller's type doesn't have, or has as wide as what's
// written, lowers as it did, and a name that can't be read stops. The caller's own value written back (v: from.v)
// fits by what it's read from, unless the members of a union caller hold the field as different types, or one
// lacks it: other.v is a T['v'] too, and may be another member's.
func (lowering *lowering) callerPartSpread(literal *ast.Node) error {
	if lowering.typeMapper == nil {
		return nil
	}
	var spread *checker.Type
	var caller *checker.Type
	for _, property := range literal.AsObjectLiteralExpression().Properties.Nodes {
		if property.Kind == ast.KindSpreadAssignment {
			spread = lowering.checker.GetTypeAtLocation(property.Expression())
			caller = nil
			if couldContainTypeVariables(lowering.checker, spread) {
				caller = lowering.concrete(spread)
			}
			continue
		}
		if caller == nil {
			continue
		}
		name, readable := lowering.literalMemberKey(property)
		if !readable {
			return lowering.notYet(property, "a computed name written over a "+
				lowering.checker.TypeToString(spread)+
				"'s own fields, which may be one this caller's type holds otherwise")
		}
		written := property
		if property.Kind == ast.KindPropertyAssignment {
			written = property.AsPropertyAssignment().Initializer
		} else if property.Kind == ast.KindShorthandPropertyAssignment {
			written = property.Name()
		}
		given := lowering.concrete(lowering.checker.GetTypeAtLocation(written))
		held, everywhere := lowering.callerHolds(caller, name)
		if part := lowering.callerPartNamed(spread, name); part != nil &&
			ast.IsExpression(written) &&
			everywhere &&
			!slices.ContainsFunc(held, func(promised *checker.Type) bool { return promised != held[0] }) &&
			lowering.newCallerPartWalk().value(written, part) == nil {
			continue
		}
		for _, promised := range held {
			if lowering.enumAssignable(given, promised) && lowering.checker.IsTypeAssignableTo(given, promised) {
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
	}
	return nil
}

// callerHolds is each type a caller's value may hold at a name, and whether every member of a union holds one: each
// member by itself, since the union's own property is only one every member has, and an index signature's value where
// no property has the name.
func (lowering *lowering) callerHolds(caller *checker.Type, name string) ([]*checker.Type, bool) {
	members := []*checker.Type{caller}
	if caller.Flags()&checker.TypeFlagsUnion != 0 {
		members = caller.Types()
	}
	var held []*checker.Type
	everywhere := true
	for _, member := range members {
		if property := lowering.checker.GetPropertyOfType(member, name); property != nil {
			held = append(held, lowering.checker.GetTypeOfSymbol(property))
			continue
		}
		indexes := lowering.checker.GetIndexInfosOfType(member)
		everywhere = everywhere && len(indexes) > 0
		for _, index := range indexes {
			held = append(held, index.ValueType())
		}
	}
	return held, everywhere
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
	walk := lowering.newCallerPartWalk()
	walk.defers = true
	if found := walk.value(value, slot); found != nil {
		return lowering.callerPartRefused(value, found)
	}
	for _, deferred := range walk.literals {
		if lowering.callerPartLiterals == nil {
			lowering.callerPartLiterals = map[*ast.Node][]*checker.Type{}
		}
		lowering.callerPartLiterals[deferred.literal] = append(
			lowering.callerPartLiterals[deferred.literal],
			deferred.slot,
		)
	}
	return nil
}

// callerPartMapped judges an object literal given to a mapped type over keyof T, at each instance. A Partial<T> is an
// object only where T is: tsc makes Partial<string> string, and takes {} into Partial<T> all the same. Only a literal
// is judged here, since nothing else holds a value made elsewhere, which may have a field its type doesn't say.
func (lowering *lowering) callerPartMapped(literal *ast.Node) error {
	for _, slot := range lowering.callerPartLiterals[literal] {
		given, promised := lowering.checker.GetTypeAtLocation(literal), lowering.concrete(slot)
		if lowering.holdsCallerPart(promised) {
			return lowering.notYet(literal, "a value of type "+
				lowering.checker.TypeToString(given)+
				" given as "+
				lowering.checker.TypeToString(slot)+
				", where this call doesn't show what the caller's type argument is")
		}
		if lowering.builtAsHeld(literal, promised) &&
			lowering.checker.IsTypeAssignableTo(lowering.concrete(given), promised) {
			continue
		}
		return lowering.notYet(literal, "a value of type "+
			lowering.checker.TypeToString(given)+
			" given as "+
			lowering.checker.TypeToString(slot)+
			", which this caller's type makes "+
			lowering.checker.TypeToString(promised))
	}
	return nil
}

// builtAsHeld reports whether an object literal is built the way a slot of a type holds its value: as a record where
// the slot is one, and as a plain object otherwise. A {} written in place for a Partial<Record<string, number>> is
// built as a record, and one made on a line before, with no slot in sight, isn't (Compiler on #j21r0ss).
func (lowering *lowering) builtAsHeld(literal *ast.Node, slot *checker.Type) bool {
	held, known := lowering.representation(slot)
	if lowering.recordElement(lowering.checker.GetNonNullableType(slot)) != nil {
		return known && lowering.recordLiteralElement(literal) != nil
	}
	return known &&
		held == ir.Object &&
		len(lowering.checker.GetIndexInfosOfType(slot)) == 0 &&
		lowering.recordLiteralElement(literal) == nil
}

// callerPartUnboxed is a value of the caller's own, given where the caller's type is promised. A body reads it as the
// type parameter's bound holds it, so for T extends { readonly v: string | number } from.v is a union's box, and a
// T['v'] that's a string in this instance takes the string itself (#3zggwzt). Only a value the walk shows to be the
// caller's is taken out of its box, and the box is tested as it's opened, so a value that isn't what the type argument
// says stops there and never reaches native as another kind's address. null and undefined have a box of their own each,
// and are given as the slot holds them.
func (lowering *lowering) callerPartUnboxed(node *ast.Node, value ir.Expression) (ir.Expression, error) {
	if lowering.typeMapper == nil || value.Type() != ir.Union {
		return value, nil
	}
	slot := lowering.slotType(node)
	if slot == nil || !lowering.holdsCallerPart(slot) {
		return value, nil
	}
	held, known := lowering.representation(slot)
	if !known || held == ir.Union || held == ir.Weak || lowering.newCallerPartWalk().value(node, slot) != nil {
		return value, nil
	}
	promised := lowering.concrete(slot)
	switch held.Present() {
	case ir.Number, ir.Boolean, ir.String, ir.Object, ir.Record, ir.Array, ir.Map, ir.Closure:
	default:
		return nil, lowering.notYet(node, "the caller's own value as "+
			lowering.checker.TypeToString(slot)+
			", which this caller's type makes "+
			lowering.checker.TypeToString(promised)+
			" and its bound holds in a box")
	}
	builder := lowering.libraryArrayBuilder([]ir.Expression{value})
	boxed := builder.read(builder.parameters[0])
	opened := fit(ir.Narrow{
		Value:   boxed,
		To:      held.Present(),
		Checked: true,
		Message: "a caller's own value isn't the " + lowering.checker.TypeToString(promised) + " its type argument says",
	}, held)
	if lowering.includesNull(promised) {
		opened = ir.Conditional{
			Condition: ir.IsNull{Value: boxed},
			WhenTrue:  ir.Null{Of: held},
			WhenNot:   opened,
			Of:        held,
		}
	}
	if lowering.includesUndefined(promised) {
		opened = ir.Conditional{
			Condition: ir.IsUndefined{Value: boxed},
			WhenTrue:  fit(ir.Undefined{}, held),
			WhenNot:   opened,
			Of:        held,
		}
	}
	return builder.finish("caller_part_unboxed", opened), nil
}

// callerPartRefused is the stop. A value typed as wide as the constraint may be the caller's own, read somewhere the
// walk doesn't follow, so it's not yet; anything narrower is one the body made, and is refused.
func (lowering *lowering) callerPartRefused(node *ast.Node, found *callerPart) error {
	source, target := lowering.checker.TypeToString(found.source), lowering.checker.TypeToString(found.target)
	if found.target.Flags()&(checker.TypeFlagsConditional|checker.TypeFlagsIndex) != 0 ||
		lowering.unopenedPart(found.target) {
		return lowering.notYet(node, "a value of type "+
			source+
			" given as "+
			target+
			", which waits on the caller's type arguments, where nothing shows it's the caller's own")
	}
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

func (lowering *lowering) newCallerPartWalk() *callerPartWalk {
	return &callerPartWalk{
		lowering: lowering,
		passed:   map[[2]*checker.Type]bool{},
		reading:  map[*ast.Node]bool{},
	}
}
