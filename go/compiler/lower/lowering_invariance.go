package lower

import (
	"slices"
	_ "unsafe"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/load"
)

// Mutable locations are invariant in 0.1 (Adamic.md, adamic/invariant-mutable): tsc relates an
// array's elements, a property and a map's values covariantly, so a Dog[] is accepted as an Animal[],
// and the wider name can then write a cat where the dogs are read. Stage 0 doesn't run cohere's lint,
// so it refuses the same views itself, before lowering: every place a value goes into a typed slot
// (an initializer, an assignment, an argument, a return, a literal's property or element), the value's
// type is walked against the slot's, all the way down, as the Weak view check walks them.
//
// At each mutable slot the wider side can write, what it writes must be something the narrower side
// can read: the slot's type in the target must be assignable to its type in the source. tsc proved
// the other direction when it accepted the site, so together the slot is invariant. A readonly slot
// only reads, and stays covariant.
//
// In .a, an index signature is a slot too, under every name a declared property doesn't take: a
// declared property seen through a wider one can be written what it can't hold, and a dictionary
// seen through a declared property can be read as what it doesn't hold (records_declared_keys.go).
//
// Two shapes reach a mutable array where tsc's relation can't be walked part by part, and each is
// judged as cohere's rule judges it (cohere 838c6516):
//   - A type parameter target (const pack: Pack = narrow, Narrow extends Pack extends Animal[]): what
//     Pack holds is no type to compare against until it's instantiated, so a type parameter whose
//     constraint can be written is one mutable slot, and only the parameter itself (or it narrowed,
//     as T & {}) fills it.
//   - An intersection with an array (Dog[] & { tag } into Animal[] & { tag }): its array, tuple and
//     container members are paired member by member, as well as its properties.

// widening is a view refused: the parts of the source and the target at the slot where the target can
// write what the source can't read.
type widening struct {
	source, target *checker.Type

	// readonlyField names a readonly field seen as a writable one, when that's the slot.
	readonlyField string
	enum          bool

	// methodField names a method seen as a writable field, when that's the slot (#9dmh4em).
	methodField string

	// parameter is a function's parameter of type source seen as taking target, which it can't.
	parameter bool

	// genericMethod names a generic method, of type source, seen as the view's method of type target,
	// which stage 0 doesn't relate yet (widenedProperties).
	genericMethod string

	// unfixedGeneric is a generic function, of type source, seen as target, which fixes none of the
	// source's type parameters that its instantiation needs, so one falls back to a constraint holding
	// any (rule G, widened).
	unfixedGeneric bool

	// declaredKey names a declared property an index signature reaches in .a (records_declared_keys.go):
	// the target's index signature can write target under it where source is declared, or, when
	// dictionary is set, the source's index signature holds source where the target reads it as target.
	declaredKey string
	dictionary  bool

	// viewed is the value seen, when it's one branch of a conditional whose own type tsc reduced to
	// the wider side (flag ? options : dict is a Dict), so a refusal can name it.
	viewed *checker.Type

	// hiding says the write is one tsc accepts by assignability that can store a value hiding a field the
	// slot's readers expect (writeHidesField, hidingWrite), so a rule that names that field's path itself
	// (provenRelation's optionalRelationFailure) may name it first.
	hiding bool

	// functionAsObject is a function value, of type source, seen as target, an object type with no call or
	// construct signature that tsc relates it to by its members (functionSeenAsObject, #ppkjh2p).
	functionAsObject bool
}

// functionSeenAsObject says whether a value of type from is a function, one with a call signature, no construct
// signature and no properties of its own, seen as to, an object type with properties and neither a call nor a construct
// signature, other than lib's Function (`const fn: Named = function named() {}` with Named's readonly name: string).
// tsc relates the two by the function's own members, name, length, call and the rest, or by fields all
// optional, but stage 0 holds a function as a closure, and a reader of to expects an object: the JavaScript
// backend read the closure's fields as undefined where Node reads the function's name, and native handed
// clang a closure in an object slot (#ppkjh2p, Language's e05, e06 and e08). Every slot the invariant-mutable
// walk judges reaches it, since widenedPast is that walk's one pair: an initializer, an assignment, an
// argument, a return and a literal's member each relate their value here, a union target member by member
// above, and a fresh function expression here too through freshFunctionWidened's signatureless slot. A class
// constructor, which has a construct signature, is a value of its own (#s03ndgw), and lib's Function, a
// callable library target, or a target with no properties ({}) is left as it was.
func (lowering *lowering) functionSeenAsObject(from, to *checker.Type) bool {
	if from.Flags()&checker.TypeFlagsObject == 0 || to.Flags()&checker.TypeFlagsObject == 0 {
		return false
	}
	if len(lowering.checker.GetSignaturesOfType(from, checker.SignatureKindCall)) == 0 ||
		len(lowering.checker.GetSignaturesOfType(from, checker.SignatureKindConstruct)) != 0 {
		return false
	}
	if len(lowering.checker.GetPropertiesOfType(from)) != 0 {
		// A callable interface with fields of its own (`interface Doc extends Node { (value: number): number }`)
		// is an object type of its own, held and judged as one, never a bare function's closure.
		return false
	}
	if len(lowering.checker.GetSignaturesOfType(to, checker.SignatureKindCall)) != 0 ||
		len(lowering.checker.GetSignaturesOfType(to, checker.SignatureKindConstruct)) != 0 {
		return false
	}
	if len(lowering.checker.GetPropertiesOfType(to)) == 0 {
		return false
	}
	// lib's Function and its two apparent types are the callable library targets Adamic's ruling leaves as they
	// are. Every other library type stops like the program's own: a mapped type over a program shape
	// (Readonly<Shape> read name as undefined on the JavaScript backend, Compiler's probe on #ppkjh2p), and Object.
	return !lowering.isLibraryType(to, "Function", "CallableFunction", "NewableFunction")
}

// widened finds the first mutable slot at which a value of type from, seen as type to, could be
// written something it can't hold, or returns nil.
func (lowering *lowering) widened(from *checker.Type, to *checker.Type, visited map[[2]*checker.Type]bool) *widening {
	return lowering.widenedPast(from, to, nil, visited)
}

// viewCastSlot names one field of one holder type, as widenedProperties visits it: the holder is the type the
// field is read on, after undefined is taken out and a union is split into its members.
type viewCastSlot struct {
	holder *checker.Type
	field  string
}

// widenedPast is widened, but walking past each field visit past names (viewCastEnumSlots): a view cast's
// member-literal slots, checked at every read through the view, so the walk judges everything else. It's
// threaded only where the walk relates parts of the same value (a union's members, a type parameter's
// constraint, a container's elements, a field's value), and every arm judges as it always has; a nil past
// is widened.
// Mutates: visited is the walk's set of pairs met, shared with every call the walk makes, so each pair is judged once.
func (lowering *lowering) widenedPast(
	givenFrom *checker.Type,
	givenTo *checker.Type,
	past map[viewCastSlot]bool,
	visited map[[2]*checker.Type]bool,
) *widening {
	// #bv59a0r: undefined and null enter a union through their own member, not through a
	// writable type parameter left after withoutUndefined removes the undefined member.
	if (givenFrom.Flags() == checker.TypeFlagsUndefined || givenFrom.Flags() == checker.TypeFlagsNull) &&
		givenTo.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range givenTo.Types() {
			if member.Flags()&givenFrom.Flags() != 0 {
				return nil
			}
		}
	}
	// A value held as this union admits only writes every arm accepts. Reads
	// through one arm go through a checked cast or a narrowing, and a narrowing to
	// object arms a call may undo is read through a checked view of the declared type
	// (narrowedArmView, from narrowedArmReadGap in narrowed_nullish.go, #qjcwp8v),
	// so a stale arm stops loudly at the field it lacks. Keep this premise when
	// lifting the floor to read the declared type (#3twb8ab).
	if lowering.sameUnionView(givenFrom, givenTo) {
		return nil
	}
	// from and to are the two types less undefined, as every arm below judges them.
	from, to := lowering.withoutUndefined(givenFrom), lowering.withoutUndefined(givenTo)
	if from == to || visited[[2]*checker.Type{from, to}] || from.Flags()&checker.TypeFlagsNever != 0 {
		return nil
	}
	visited[[2]*checker.Type{from, to}] = true
	if from.Flags()&checker.TypeFlagsTypeParameter != 0 && !slices.ContainsFunc(
		lowering.definedMembers(to),
		func(member *checker.Type) bool { return member.Flags()&checker.TypeFlagsTypeParameter != 0 },
	) {
		// In a body a type parameter is known only by its constraint, and every value of it is a value of
		// that constraint (Adamic.md#classes.generic-body-proof), so it's read at its base constraint, through chains
		// (U extends T, T extends number reads number), and judged by every arm below as a value of that type is. The
		// open enum arms never saw the constraint, so tsc's createBaseToken<Token<TKind>> relating TKind, TKind extends
		// SyntaxKind, to Node's kind was refused as an unproven value (#snypn8c c5, Adamic's ruling). It's never a pass
		// of its own: T extends number into an enum member slot is number there, and refused as number is
		// (Adamic.md#enums.member-specific-annotation). A slot that is a type parameter, or a union naming one (T |
		// null), is left to the arms that judge it, which relate the source by its own name: Narrow seen as T is a view
		// of T's slot, which reading Narrow at its constraint would no longer name.
		if constraint := lowering.checker.GetBaseConstraintOfType(from); constraint != nil {
			return lowering.widenedPast(constraint, to, past, visited)
		}
	}
	if from.Flags()&checker.TypeFlagsIndexedAccess != 0 &&
		typeParameterAccess(from) &&
		!slices.ContainsFunc(lowering.definedMembers(to), func(member *checker.Type) bool {
			return member.Flags()&(checker.TypeFlagsTypeParameter|checker.TypeFlagsIndexedAccess) != 0
		}) {
		// An indexed access over a type parameter, T["kind"] with T extends Node, is read at its base constraint
		// as the type parameter is above, Node's kind, and judged by every arm below as a value of that type is:
		// tsc's createMissingNode hands its T["kind"] to createToken<TKind extends SyntaxKind>, and finishNode's
		// Token<T["kind"]> relates it to Node's kind, each refused by the open enum arm as an unproven value
		// (Adamic's c5 ruling, Adamic.md#classes.generic-body-proof, applied by Compiler to an indexed access on
		// #snypn8c c5'). Everything else fails closed to the arms below as on main: an access over anything but a bare
		// type parameter, a constraint that is missing or generic (accessConstraint), and a slot that is, or names, a
		// type variable, so T["kind"] seen as U["kind"], or as T, is judged by its own name.
		if constraint := lowering.accessConstraint(from); constraint != nil {
			return lowering.widened(constraint, to, visited)
		}
	}
	if lowering.openNumericEnumType(to) {
		for _, member := range lowering.definedMembers(from) {
			if !lowering.enumAssignable(member, to) {
				return &widening{source: from, target: to, enum: true}
			}
		}
		return nil
	}
	if to.Flags()&checker.TypeFlagsNumberLiteral != 0 && lowering.openNumericEnumType(from) {
		return &widening{source: from, target: to, enum: true}
	}
	if members := lowering.definedMembers(from); len(members) > 1 {
		// A union is any one of its members, each seen as the target.
		for _, member := range members {
			if found := lowering.widenedPast(member, to, past, visited); found != nil {
				return found
			}
		}
		return nil
	}
	if members := lowering.definedMembers(to); len(members) > 1 {
		// Seen as a union, a value is seen as each member it can be, and narrowing picks any of them
		// to write through. For a declared key, a value entering a union that names its own type stays
		// that member (#6c4swvt G2, records.go), and seeing the union as another member later is a view
		// of its own, judged there.
		if lowering.declaredKeys {
			for _, member := range members {
				if member == from {
					return nil
				}
			}
		}
		if from.Flags()&checker.TypeFlagsNumberLike != 0 && lowering.openEnumSlot(to) {
			// A number's arm is judged against the slot's enum part alone, and a whole numeric enum there
			// holds any number (Adamic.md#enums.open-numeric-enums), as the open enum arm above says of the enum on its
			// own. tsc lets a number into each of its member literals, so the walk below would pick the first and
			// refuse what the slot takes (#snypn8c c2). An object's arm still walks the object members below.
			return nil
		}
		taken := false
		for _, member := range members {
			if !lowering.checker.IsTypeAssignableTo(from, member) {
				continue
			}
			taken = true
			if found := lowering.widenedPast(from, member, past, visited); found != nil {
				return found
			}
		}
		if !taken && lowering.structured(from) {
			// A value no one member takes is one tsc let in by decomposing a discriminated union: its
			// whole open enum tag split into the members' literals, each slot then promising one literal
			// the value may not hold (#egmxf20, openEnumTagDecomposed).
			for _, member := range members {
				if member.Flags()&checker.TypeFlagsPrimitive != 0 {
					continue
				}
				for _, viewed := range lowering.checker.GetPropertiesOfType(member) {
					inside := lowering.checker.GetPropertyOfType(from, viewed.Name())
					if inside == nil || past[viewCastSlot{member, viewed.Name()}] {
						continue
					}
					source, slot := lowering.checker.GetTypeOfSymbol(
						inside,
					), lowering.checker.GetNonNullableType(lowering.checker.GetTypeOfSymbol(viewed))
					if lowering.openEnumTagDecomposed(source, slot) {
						return &widening{source: source, target: slot, enum: true}
					}
				}
			}
		}
		return nil
	}
	if to.Flags()&checker.TypeFlagsTypeParameter != 0 {
		if lowering.narrowedFrom(from, to) {
			return nil
		}
		if constraint := lowering.checker.GetBaseConstraintOfType(
			to,
		); constraint != nil && lowering.canWrite(constraint, map[*checker.Type]bool{}) {
			return &widening{source: from, target: to}
		}
		return nil
	}
	if from.Flags()&checker.TypeFlagsTypeParameter != 0 {
		// What it can be is what its constraint allows: seen as anything wider, it's that seen so. A
		// constrained one reaches here only through a slot that is or names a type parameter, which the
		// read above leaves to the arms between.
		constraint := lowering.checker.GetBaseConstraintOfType(from)
		if constraint == nil {
			return nil
		}
		return lowering.widenedPast(constraint, to, past, visited)
	}
	if !lowering.enumAssignable(from, to) {
		return &widening{source: from, target: to, enum: true}
	}
	if lowering.functionSeenAsObject(from, to) {
		return &widening{source: from, target: to, functionAsObject: true}
	}
	if !lowering.structured(from) || !lowering.structured(to) {
		// A class instance target is walked as any object is: its fields are slots as a literal's
		// are, so Box<Dog> seen as Box<Animal>, or a plain object seen as a class, is judged by them.
		return nil
	}
	if lowering.declaredKeys {
		if found := lowering.declaredKeyWidened(from, to, nil, false); found != nil {
			return found
		}
	}
	if source, target := lowering.recordElement(from), lowering.recordElement(to); source != nil && target != nil {
		// Nothing writes through a readonly index, so a record seen as a readonly record may widen what its
		// values are read as (records_readonly.go), as a readonly array may widen its element. The way back
		// is a widening whatever the two index types say: a readonly record may hold a narrower record (tsc's
		// WatchOptions seen as Readonly<OptionsBase>), so seen as a writable record it could write what that
		// record's own reads don't promise, and tsc, unlike for arrays, lets it.
		fromReadonly, toReadonly := lowering.readonlyIndexType(
			lowering.concrete(from),
		), lowering.readonlyIndexType(lowering.concrete(to))
		if fromReadonly && !toReadonly {
			return &widening{source: from, target: to}
		}
		if !toReadonly && !lowering.checker.IsTypeAssignableTo(target, source) {
			return &widening{source: source, target: target}
		}
		if !toReadonly && lowering.writeHidesField(target, source) {
			return lowering.hidingWrite(source, target, visited)
		}
		return lowering.widened(source, target, visited)
	}
	fromSignatures := lowering.checker.GetSignaturesOfType(from, checker.SignatureKindCall)
	toSignatures := lowering.checker.GetSignaturesOfType(to, checker.SignatureKindCall)
	if len(fromSignatures) > 0 && len(toSignatures) > 0 {
		// A function seen as another is handed the other's arguments, and its results are seen as
		// the other's: each a view of its own.
		if lowering.censusNeverRestSignature(toSignatures[0]) {
			if lowering.censusDiscardedMarkerPredicate(fromSignatures[0], toSignatures[0]) {
				return nil
			}
			source := lowering.checker.GetReturnTypeOfSignature(fromSignatures[0])
			target := lowering.checker.GetReturnTypeOfSignature(toSignatures[0])
			if !lowering.checker.IsTypeAssignableTo(source, target) {
				return &widening{source: source, target: target}
			}
			return lowering.widened(source, target, visited)
		}
		if len(fromSignatures) == 1 &&
			len(toSignatures) == 1 &&
			len(fromSignatures[0].TypeParameters()) > 0 &&
			!slices.Equal(fromSignatures[0].TypeParameters(), toSignatures[0].TypeParameters()) {
			// A generic function seen as another signature is related as tsc relates it (relater.go,
			// compareSignaturesRelated): the target's own type parameters held opaque (its canonical
			// signature), and the source instantiated in that context by the checker's inference, so
			// @types/node's setTimeout<TArgs> seen as a slot's <A>(callback: (...args: NoInfer<A>) => void,
			// ms, ...args: A) is judged with TArgs as A (rule G, #7fd51gk). The walk below is unchanged.
			// A type parameter the target doesn't fix falls back to its constraint, and one holding any
			// would hand the walk an any it accepts anything into, so that instantiation stops instead.
			target := toSignatures[0]
			if len(target.TypeParameters()) > 0 {
				target = checker.CheckerGetCanonicalSignature(lowering.checker, target)
			}
			instantiated := instantiateSignatureInContextOf(lowering.checker, fromSignatures[0], target, nil, nil)
			if lowering.signatureAny(instantiated, target) != nil &&
				lowering.signatureAny(fromSignatures[0], target) == nil {
				return &widening{source: from, target: to, unfixedGeneric: true}
			}
			fromSignatures, toSignatures = []*checker.Signature{instantiated}, []*checker.Signature{target}
		}
		if found := lowering.widenedParameters(fromSignatures[0], toSignatures[0], visited); found != nil {
			return found
		}
		return lowering.widened(
			lowering.checker.GetReturnTypeOfSignature(fromSignatures[0]),
			lowering.checker.GetReturnTypeOfSignature(toSignatures[0]),
			visited,
		)
	}
	fromContainers := lowering.containers(from)
	for _, viewed := range lowering.containers(to) {
		for _, inside := range fromContainers {
			if !lowering.sameContainer(inside, viewed) {
				continue
			}
			if found := lowering.widenedElements(inside, viewed, past, visited); found != nil {
				return found
			}
			break
		}
	}
	if to.Flags()&checker.TypeFlagsObject != 0 && len(lowering.containers(to)) > 0 {
		// An array, tuple, map or set: its elements are its slots, and its own properties (length,
		// size) are numbers on both sides.
		return nil
	}
	return lowering.widenedProperties(from, to, nil, past, false, visited)
}

// typeParameterAccess reports whether an indexed access's object is a bare type parameter, T in T["kind"]. A
// this type is a type parameter to the checker, but no signature declares it, so an access over it fails closed.
func typeParameterAccess(access *checker.Type) bool {
	object := access.AsIndexedAccessType().ObjectType()
	return object.Flags()&checker.TypeFlagsTypeParameter != 0 && !object.AsTypeParameter().IsThisType()
}

// accessConstraint is the base constraint widened reads an indexed access over a type parameter at, or nil where
// the read fails closed: no constraint, or a generic one. A constraint is generic when it could still hold a type
// variable, as the checker asks before it instantiates a type (couldContainTypeVariables). That's asked of the
// access's own constraint, one step up, which T extends { kind: U } gives as U: the base constraint reads on
// through U to U's own constraint, so it no longer names U, and an own constraint that holds no type variable is
// its own base constraint already.
func (lowering *lowering) accessConstraint(access *checker.Type) *checker.Type {
	if own := constraintOfIndexedAccess(
		lowering.checker,
		access,
	); own == nil || couldContainTypeVariables(lowering.checker, own) {
		return nil
	}
	return lowering.checker.GetBaseConstraintOfType(access)
}

// Unsafe: this declaration is getConstraintOfIndexedAccess's own signature in the checker go.work pins, its receiver
// first.
//
//go:linkname constraintOfIndexedAccess github.com/microsoft/TypeScript/tsc/internal/checker.(*Checker).getConstraintOfIndexedAccess
func constraintOfIndexedAccess(receiver *checker.Checker, access *checker.Type) *checker.Type

// Unsafe: this declaration is couldContainTypeVariablesWorker's own signature in the checker go.work pins, its
// receiver first.
//
//go:linkname couldContainTypeVariables github.com/microsoft/TypeScript/tsc/internal/checker.(*Checker).couldContainTypeVariablesWorker
func couldContainTypeVariables(receiver *checker.Checker, proven *checker.Type) bool

// widenedParameters is the half of widened's signature relation that judges what a function is handed:
// each of from's parameters seen as taking to's at the same position. A literal's method judges its
// parameters here and what it returns at its own return statements (literalMethodRefusal).
func (lowering *lowering) widenedParameters(
	from *checker.Signature,
	to *checker.Signature,
	visited map[[2]*checker.Type]bool,
) *widening {
	// Each position the viewed signature hands an argument to (anyRelatedPositions), typed as a
	// call there sees it: a rest parameter gives its element at that position, never its whole
	// tuple or array, so a listener `(seen: Error) => void` seen as `(...args: [error: Error]) =>
	// void` is related Error to Error (#6xzs6gj).
	for position := range anyRelatedPositions(from, to) {
		takes, given := lowering.callableParameterTypeAt(from, position), lowering.callableParameterTypeAt(to, position)
		if !lowering.enumAssignable(given, takes) || !lowering.checker.IsTypeAssignableTo(given, takes) {
			// tsc relates a method's parameters both ways (method bivariance), so a method taking
			// a Dog can be seen as one taking any Animal, and handed a Cat.
			return &widening{source: takes, target: given, parameter: true}
		}
		if found := lowering.widened(given, takes, visited); found != nil {
			return found
		}
	}
	return nil
}

// widenedProperties walks to's properties against from's, but those skip names and those past names on to
// (widenedPast): each field a slot to can write unless it's readonly, and each method a function view of its
// own. A copy's fields (fresh) are slots of their own, which nothing else writes, so only what they hold is
// walked.
func (lowering *lowering) widenedProperties(
	from *checker.Type,
	to *checker.Type,
	skip map[string]bool,
	past map[viewCastSlot]bool,
	fresh bool,
	visited map[[2]*checker.Type]bool,
) *widening {
	for _, viewed := range lowering.checker.GetPropertiesOfType(to) {
		inside := lowering.checker.GetPropertyOfType(from, viewed.Name())
		if inside == nil || skip[viewed.Name()] || past[viewCastSlot{to, viewed.Name()}] {
			continue
		}
		source, target := lowering.checker.GetTypeOfSymbol(inside), lowering.checker.GetTypeOfSymbol(viewed)
		if viewed.Flags()&ast.SymbolFlagsMethod == 0 &&
			inside.Flags()&ast.SymbolFlagsMethod != 0 &&
			!lowering.hostDeclaredSymbol(inside) &&
			!fresh &&
			!lowering.checker.IsReadonlySymbol(viewed) &&
			(!lowering.enumAssignable(target, source) ||
				!lowering.checker.IsTypeAssignableTo(target, source) ||
				lowering.writeHidesField(target, source)) {
			// A method seen as a writable field is a slot the view writes: tsc admits
			// `const view: { fail: () => void } = { fail(): never { ... } }`, and view.fail = () => {} then
			// puts a returning function where the method's type promises never. A write to the method
			// itself is refused as an unbound method, but the field can be written through the view, so the
			// field's rule applies: the view may write only what the method's type holds (#9dmh4em,
			// Optimizer's probe on #8n7eet3, Adamic's ruling). A readonly field, and a method seen as a
			// method, write nothing here. A host's own method (hostDeclaredSymbol: process's, a Hash's, a
			// RegExp's) is judged by the host rules, which stop a view of it or a write to it in their own
			// words (nodeHostObject, the unstored-member rule, the host binding's relation).
			return &widening{source: source, target: target, methodField: viewed.Name()}
		}
		if viewed.Flags()&ast.SymbolFlagsMethod != 0 || inside.Flags()&ast.SymbolFlagsMethod != 0 {
			// A method isn't a slot anything writes, but what it returns and takes are views: the
			// program's own methods. The library's (an Iterable's, an array's own) are left to the
			// rules for the library's types.
			if len(viewed.Declarations()) == 0 || load.IsLibrary(ast.GetSourceFileOfNode(viewed.Declarations()[0])) {
				continue
			}
			if lowering.generic(target) || lowering.generic(source) {
				// A generic method, on either side, has no one type to compare until its type parameters
				// are related, and tsc relates a method's parameters both ways: a handle<T>(x: Dog) seen as
				// handle<T>(x: Animal) is handed a Cat (#q6gs98r). Only a method type identical to the
				// view's, under the checker's identity relation, is the same method. Any other view of a
				// generic method is related by rule G when each side is one signature, and an overload set
				// stops unjudged rather than passing (#7fd51gk). A host's own generic method,
				// declared only in TypeScript's library or Node's (hostDeclaredSymbol), keeps the path it had
				// before this stop: FSWatcher's on, seen as sys.ts's FsWatchWorkerWatcher's, is judged by its
				// run-time event check and its any overload's relation, and Performance's members by
				// nodeProcessStorageABI's signature scan. A generic the view alone brings (process.chdir
				// seen as chdir<T>(directory: string | number)) isn't the host's, so that view stops too.
				if source == target ||
					checker.CheckerIsTypeIdenticalTo(lowering.checker, source, target) ||
					lowering.hostDeclaredSymbol(inside) && lowering.generic(source) {
					continue
				}
				if len(lowering.checker.GetSignaturesOfType(source, checker.SignatureKindCall)) != 1 ||
					len(lowering.checker.GetSignaturesOfType(target, checker.SignatureKindCall)) != 1 {
					// An overload set has no one signature to relate, so it stays unjudged and stops.
					return &widening{source: source, target: target, genericMethod: viewed.Name()}
				}
				// One signature on each side is related as a function value is (widened's rule G), so the
				// parameters a view narrows are refused there, with the method's own types.
				if found := lowering.widened(source, target, visited); found != nil {
					return found
				}
				continue
			}
			if found := lowering.widened(source, target, visited); found != nil {
				return found
			}
			continue
		}
		if !fresh && !lowering.checker.IsReadonlySymbol(viewed) && lowering.checker.IsReadonlySymbol(inside) {
			// tsc ignores readonly when it relates properties, so a readonly field, which may hold
			// something narrower than its type says (it's covariant), can be seen as a writable one,
			// and the wider type written into it. Only the identical type, which this walk never
			// enters, is the same field.
			return &widening{source: source, target: target, readonlyField: viewed.Name()}
		}
		if !fresh &&
			!lowering.checker.IsReadonlySymbol(viewed) &&
			(!lowering.enumAssignable(target, source) || !lowering.checker.IsTypeAssignableTo(target, source)) {
			return &widening{source: source, target: target}
		}
		if !fresh && !lowering.checker.IsReadonlySymbol(viewed) && lowering.writeHidesField(target, source) {
			return lowering.hidingWrite(source, target, visited)
		}
		if found := lowering.widenedPast(source, target, past, visited); found != nil {
			return found
		}
	}
	return nil
}

// hostDeclaredSymbol reports whether every declaration of a symbol, through its roots, is in TypeScript's
// bundled library or Node's types: a member the host implements, never a body the program wrote.
func (lowering *lowering) hostDeclaredSymbol(symbol *ast.Symbol) bool {
	roots := lowering.checker.GetRootSymbols(symbol)
	if len(roots) == 0 {
		return false
	}
	for _, root := range roots {
		if len(root.Declarations()) == 0 {
			return false
		}
		for _, declaration := range root.Declarations() {
			file := ast.GetSourceFileOfNode(declaration)
			if !load.IsLibrary(file) && !load.IsNodeLibrary(file) {
				return false
			}
		}
	}
	return true
}

// signatureAny is the first position where a member typed any in from meets one in to that isn't any or
// unknown, through the return (covariantly) and every parameter a caller of to passes (contravariantly),
// as anyRelatedSignatures walks them, or nil.
func (lowering *lowering) signatureAny(from, to *checker.Signature) *anyRelation {
	seen := map[[2]*checker.Type]bool{}
	if found := lowering.anyContained(
		lowering.checker.GetReturnTypeOfSignature(from),
		lowering.checker.GetReturnTypeOfSignature(to),
		0,
		seen,
	); found != nil {
		return found
	}
	for position := range anyRelatedPositions(from, to) {
		if found := lowering.anyContained(
			lowering.checker.GetTypeAtPosition(to, position),
			lowering.checker.GetTypeAtPosition(from, position),
			0,
			seen,
		); found != nil {
			return found
		}
	}
	return nil
}

// generic reports whether a function type has a type parameter of its own.
func (lowering *lowering) generic(proven *checker.Type) bool {
	for _, signature := range lowering.checker.GetSignaturesOfType(proven, checker.SignatureKindCall) {
		if len(signature.TypeParameters()) > 0 {
			return true
		}
	}
	return false
}

// widenedElements walks an array's, a tuple's, a map's or a set's type arguments in from against
// to's, each a slot to can write unless it's read only.
func (lowering *lowering) widenedElements(
	from *checker.Type,
	to *checker.Type,
	past map[viewCastSlot]bool,
	visited map[[2]*checker.Type]bool,
) *widening {
	return lowering.widenedArguments(from, to, lowering.mutableContainer(to), past, visited)
}

// mutableContainer is whether a container's own slots, its elements, can be written through it.
func (lowering *lowering) mutableContainer(container *checker.Type) bool {
	return !lowering.isLibraryType(container, "ReadonlyArray", "ReadonlyMap", "ReadonlySet") &&
		!(checker.IsTupleType(container) && container.TargetTupleType().IsReadonly())
}

// widenedArguments is widenedElements with whether to's own slots can be written given: a fresh
// container's can't be written through anything else (freshValue).
func (lowering *lowering) widenedArguments(
	from *checker.Type,
	to *checker.Type,
	mutable bool,
	past map[viewCastSlot]bool,
	visited map[[2]*checker.Type]bool,
) *widening {
	fromArguments, toArguments := lowering.checker.GetTypeArguments(from), lowering.checker.GetTypeArguments(to)
	if checker.IsTupleType(from) && !checker.IsTupleType(to) && len(toArguments) == 1 {
		// A tuple seen as an array: every element of it is seen as the array's element.
		widenedTo := make([]*checker.Type, len(fromArguments))
		for index := range widenedTo {
			widenedTo[index] = toArguments[0]
		}
		toArguments = widenedTo
	}
	for index := 0; index < len(fromArguments) && index < len(toArguments); index++ {
		source, target := fromArguments[index], toArguments[index]
		if mutable &&
			(!lowering.enumAssignable(target, source) || !lowering.checker.IsTypeAssignableTo(target, source)) {
			return &widening{source: source, target: target}
		}
		if mutable && lowering.writeHidesField(target, source) {
			return lowering.hidingWrite(source, target, visited)
		}
		if found := lowering.widenedPast(source, target, past, visited); found != nil {
			return found
		}
	}
	return nil
}

// writeHidesField says whether a write of a value of type written, into a slot whose readers read it as
// read, can store a value hiding a field those readers expect (#4ysqm2m): tsc lets the write through, since
// written is assignable to read, but written lacks a field read declares optional, or holds it only as a
// library member the runtime's shape lacks. It's the hiding rule's walk (optionalWidened, rule 3300's) run in
// the write direction, which no read site judges: the slot's own readers read what was stored as read, so a
// Target[] seen as Source[] takes a Source whose hidden label a read through Target then takes as a string.
// Each road the invariant-mutable rule judges a write by assignability asks it too: a mutable container's
// element (widenedArguments), a writable field (widenedProperties), a method seen as a writable field, a
// writable record's value, and a literal setter's parameter. It judges the type, never the value that flows,
// so an honest Source is refused where a lying one would be, as the declared-keys rule judges (#npqr3sx).
func (lowering *lowering) writeHidesField(written, read *checker.Type) bool {
	return lowering.optionalWidened(written, read, nil, map[[2]*checker.Type]bool{}) != nil
}

// hidingWrite is the widening a write writeHidesField finds makes, a slot of type source written a target.
// Where the declared-key rule is judging (l.declaredKeys, .a's recordDeclaredKeyRefusal, rule 1975), a
// record's declared property the write's index signature can land under is the same hazard seen from the
// record's side, and that rule refuses only a widening that names it (found.declaredKey): a plain one from
// here would let it pass, and recordStorageView's storage stop name the view first (r09_array.a, #npqr3sx).
// So the declared-key finding comes first where the walk below reaches one, and the plain widening
// otherwise, marked hiding, which refuses at the invariant-mutable rule as before unless a rule naming the
// field's path names it first (provenRelation). It only picks which finding names the hazard: a write
// writeHidesField found is refused either way.
func (lowering *lowering) hidingWrite(source, target *checker.Type, visited map[[2]*checker.Type]bool) *widening {
	if lowering.declaredKeys {
		if found := lowering.widened(source, target, visited); found != nil && found.declaredKey != "" {
			return found
		}
	}
	return &widening{source: source, target: target, hiding: true}
}

// containers is a type's arrays, tuples, maps and sets, weak ones included: itself, or its members that
// are, when it's an intersection. A WeakMap's or WeakSet's type arguments are slots as a Map's are, so a
// WeakSet<Keyed> seen as a WeakSet<object> stops here, as a Map does, where its methods would otherwise
// take the wider type's keys.
func (lowering *lowering) containers(proven *checker.Type) []*checker.Type {
	members := []*checker.Type{proven}
	if proven.Flags()&checker.TypeFlagsIntersection != 0 {
		members = proven.Types()
	}
	var found []*checker.Type
	for _, member := range members {
		if member.Flags()&checker.TypeFlagsObject != 0 && member.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
			(lowering.isArrayType(member) ||
				checker.IsTupleType(member) ||
				lowering.isLibraryType(member, "Map", "ReadonlyMap", "Set", "ReadonlySet", "WeakMap", "WeakSet")) {
			found = append(found, member)
		}
	}
	return found
}

// sameContainer reports whether two containers are the same kind, whose type arguments pair up: two
// arrays or tuples (readonly or not), two maps, two sets, two WeakMaps or two WeakSets.
func (lowering *lowering) sameContainer(from *checker.Type, to *checker.Type) bool {
	switch {
	case lowering.isArrayType(to) || checker.IsTupleType(to):
		return lowering.isArrayType(from) || checker.IsTupleType(from)
	case lowering.isLibraryType(to, "Map", "ReadonlyMap"):
		return lowering.isLibraryType(from, "Map", "ReadonlyMap")
	case lowering.isLibraryType(to, "WeakMap"):
		return lowering.isLibraryType(from, "WeakMap")
	case lowering.isLibraryType(to, "WeakSet"):
		return lowering.isLibraryType(from, "WeakSet")
	default:
		return lowering.isLibraryType(from, "Set", "ReadonlySet")
	}
}

// canWrite reports whether something can be written through a value of a type, at any depth: an
// array, tuple, map or set that isn't read only, or a property that isn't readonly, or one inside a
// readonly one.
// Mutates: visited is the walk's set of types met, shared with every call the walk makes, so each type is walked once.
func (lowering *lowering) canWrite(proven *checker.Type, visited map[*checker.Type]bool) bool {
	defined := lowering.withoutUndefined(proven)
	if defined == nil ||
		visited[defined] ||
		!lowering.structured(defined) ||
		len(lowering.checker.GetSignaturesOfType(defined, checker.SignatureKindCall)) > 0 {
		return false
	}
	visited[defined] = true
	if lowering.recordElement(defined) != nil {
		return true
	}
	containers := lowering.containers(defined)
	for _, container := range containers {
		if !lowering.isLibraryType(container, "ReadonlyArray", "ReadonlyMap", "ReadonlySet") &&
			!(checker.IsTupleType(container) && container.TargetTupleType().IsReadonly()) {
			return true
		}
		for _, element := range lowering.checker.GetTypeArguments(container) {
			if lowering.canWrite(element, visited) {
				return true
			}
		}
	}
	if defined.Flags()&checker.TypeFlagsObject != 0 && len(containers) > 0 {
		return false
	}
	for _, property := range lowering.checker.GetPropertiesOfType(defined) {
		if property.Flags()&ast.SymbolFlagsMethod != 0 {
			continue
		}
		if !lowering.checker.IsReadonlySymbol(property) ||
			lowering.canWrite(lowering.checker.GetTypeOfSymbol(property), visited) {
			return true
		}
	}
	return false
}

// narrowedFrom reports whether from is the type parameter to itself, or it narrowed: an intersection
// with it among its members (T & {}, what a check against undefined leaves).
func (lowering *lowering) narrowedFrom(from *checker.Type, to *checker.Type) bool {
	if from == to {
		return true
	}
	if from.Flags()&checker.TypeFlagsIntersection != 0 {
		for _, member := range from.Types() {
			if member == to {
				return true
			}
		}
	}
	return false
}

// structured reports whether a type has parts to walk: an object or an intersection.
func (lowering *lowering) structured(proven *checker.Type) bool {
	return proven.Flags()&(checker.TypeFlagsObject|checker.TypeFlagsIntersection) != 0
}

// sameUnionView compares checker identity after instantiation and removal of
// added members. The checker retains named union origins when filtering.
//
// Adamic's Nov 28 ruling on #3kz65j2 amends the Nov 19 rule A on #hjkfhws.
// A value held as a union admits only writes every arm accepts. An added arm
// declaring none of the source arms' fields gives them no new write. The only
// roads from the union to one arm are a checked cast, which stops loudly if
// the view fails, and narrowing, whose reads across a call that may undo it
// take the narrowed-arm floor (narrowedArmReadGap: a checked view of the
// declared type for an object arm in .ts, a refusal in .a, and rule 3350's
// NotYet for an array or scalar arm, an added one among them). Narrowing
// cannot take a source value into an added arm it cannot be. The runtime
// tests are typeof for primitives and Array.isArray for arrays. The typeof test stands on
// Adamic.md#shapes.optional-widening (no-optional-widening): tsc lets a primitive into an
// object-typed arm with no cast (`const e: {} = true; const w: Weak = e`),
// and that road stops at the {} step, so no source arm holds a value of an
// added primitive's typeof (Language's d01 to d04 on #3kz65j2). For the
// array test, arrayExcludedArm proves each source arm cannot be stored as an
// array (Adamic.md#enums.array-is-array-axiom).
// An added object never qualifies in practice. Its only sound test would use
// a literal tag. A shared tag fails the field check, and a tag only the added
// arm declares is unreadable on the union without an in test, whose false
// side keeps the source arms. There is no literal-tag road here.
func (lowering *lowering) sameUnionView(givenFrom, givenTo *checker.Type) bool {
	from, to := lowering.concrete(givenFrom), lowering.concrete(givenTo)
	if from.Flags()&checker.TypeFlagsUnion == 0 || to.Flags()&checker.TypeFlagsUnion == 0 {
		return false
	}
	sourceNullish, viewNullish := unionNullishFlags(from), unionNullishFlags(to)
	if sourceNullish&^viewNullish != 0 {
		return false
	}
	difference := sourceNullish ^ viewNullish
	if from == to {
		return true
	}
	source := from.Types()
	var added []*checker.Type
	for _, member := range to.Types() {
		if member.Flags()&difference == 0 && !slices.Contains(source, member) {
			added = append(added, member)
		}
	}
	if len(added) != 0 {
		kept := filterUnionView(lowering.checker, to, func(member *checker.Type) bool {
			return member.Flags()&difference == 0 && !slices.Contains(added, member)
		})
		if kept != from {
			return false
		}
		for _, member := range added {
			if !lowering.unionAdditionHasNoSharedField(member, source) ||
				!lowering.unionAdditionDistinguishable(member, source) {
				return false
			}
		}
		return true
	}
	if difference == 0 {
		return from == to
	}
	// The subset check makes this filter a no-op on the source.
	keep := func(member *checker.Type) bool { return member.Flags()&difference == 0 }
	return filterUnionView(lowering.checker, from, keep) == filterUnionView(lowering.checker, to, keep)
}

// unionAdditionPrimitive gives the flags a source arm of the same typeof may carry.
func unionAdditionPrimitive(member *checker.Type) checker.TypeFlags {
	switch member.Flags() {
	case checker.TypeFlagsBoolean, checker.TypeFlagsBooleanLiteral:
		return checker.TypeFlagsBooleanLike
	case checker.TypeFlagsNumber, checker.TypeFlagsNumberLiteral:
		return checker.TypeFlagsNumberLike
	case checker.TypeFlagsString, checker.TypeFlagsStringLiteral:
		return checker.TypeFlagsStringLike
	case checker.TypeFlagsBigInt, checker.TypeFlagsBigIntLiteral:
		return checker.TypeFlagsBigIntLike
	case checker.TypeFlagsESSymbol, checker.TypeFlagsUniqueESSymbol:
		return checker.TypeFlagsESSymbolLike
	}
	return 0
}

func (lowering *lowering) unionAdditionHasNoSharedField(added *checker.Type, source []*checker.Type) bool {
	if unionAdditionPrimitive(added) != 0 {
		// The checker exposes boxed properties on primitive types. The added
		// value itself has no fields.
		return true
	}
	array := lowering.isArrayType(added)
	for _, index := range lowering.checker.GetIndexInfosOfType(added) {
		flags := index.KeyType().Flags()
		// An array's own numeric index is checked against numeric names below.
		if flags == checker.TypeFlagsString || (flags == checker.TypeFlagsNumber && !array) {
			return false
		}
	}
	for _, arm := range source {
		for _, property := range lowering.checker.GetPropertiesOfType(arm) {
			name := property.Name()
			if lowering.checker.GetPropertyOfType(added, name) != nil ||
				(array && (name == "length" || numericPropertyName(name))) {
				return false
			}
		}
	}
	return true
}

func (lowering *lowering) unionAdditionDistinguishable(added *checker.Type, source []*checker.Type) bool {
	// An unresolved arm may include values on either side of the test.
	const unresolved = checker.TypeFlagsAnyOrUnknown | checker.TypeFlagsInstantiableNonPrimitive
	if kind := unionAdditionPrimitive(added); kind != 0 {
		for _, arm := range source {
			if arm.Flags()&(kind|unresolved|checker.TypeFlagsIntersection|checker.TypeFlagsIndex) != 0 {
				return false
			}
		}
		return true
	}
	if lowering.unbranded(added) == added && !checker.IsTupleType(added) &&
		(lowering.isArrayType(added) || lowering.isLibraryType(added, "ReadonlyArray")) {
		for _, arm := range source {
			if arm.Flags()&(unresolved|checker.TypeFlagsIntersection|checker.TypeFlagsNonPrimitive) != 0 ||
				!lowering.arrayExcludedArm(arm) {
				return false
			}
		}
		return true
	}
	return false
}

func unionNullishFlags(union *checker.Type) checker.TypeFlags {
	var flags checker.TypeFlags
	for _, member := range union.Types() {
		flags |= member.Flags() & (checker.TypeFlagsUndefined | checker.TypeFlagsNull)
	}
	return flags
}

// Unsafe: this declaration is filterType's own signature in the checker go.work pins, its receiver first.
//
//go:linkname filterUnionView github.com/microsoft/TypeScript/tsc/internal/checker.(*Checker).filterType
func filterUnionView(receiver *checker.Checker, union *checker.Type, keep func(*checker.Type) bool) *checker.Type

// withoutUndefined is a type with undefined taken out of it: the one type left, or the union itself
// when several are, whose members widened walks one by one (definedMembers).
func (lowering *lowering) withoutUndefined(proven *checker.Type) *checker.Type {
	if members := lowering.definedMembers(proven); len(members) == 1 {
		return members[0]
	}
	return proven
}

// definedMembers is a union's members but undefined, or the type itself when it isn't a union.
func (lowering *lowering) definedMembers(proven *checker.Type) []*checker.Type {
	if proven == nil {
		return nil
	}
	if proven.Flags()&checker.TypeFlagsUnion == 0 {
		return []*checker.Type{proven}
	}
	var members []*checker.Type
	for _, member := range proven.Types() {
		if member.Flags()&checker.TypeFlagsUndefined == 0 {
			members = append(members, member)
		}
	}
	return members
}

// isClassInstance is the instance side of a class, generic or not.
func isClassInstance(proven *checker.Type) bool {
	if proven.Flags()&checker.TypeFlagsObject == 0 {
		return false
	}
	if proven.ObjectFlags()&checker.ObjectFlagsClass != 0 {
		return true
	}
	return proven.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
		proven.Target() != nil &&
		proven.Target().ObjectFlags()&checker.ObjectFlagsClass != 0
}
