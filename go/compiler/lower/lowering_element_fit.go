package lower

import (
	"slices"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// An array, a map or a set stores its elements as they're held where it's made, and every read and write
// through a slot works them as the slot's element type holds them, with nothing between to convert. So a
// container made with its elements stored one way can't go where they're held another (#b8fwyfx): [0, 1]
// stores numbers, and written into "string" | (number | string)[], by an object literal's field, a
// declaration, an assignment, an argument or a return, it was pushed a boxed string and read back as
// boxes, which printed undefined and segfaulted natively where Node printed 0, 1, c. A copy
// (kinds.slice()) and a new Map did the same in a plain (number | string)[] or Map<string, number | string>
// slot, read only too. invariant-mutable lets a fresh container's own slots widen (freshOrWidened), since
// nothing else reads it at its own type; that says nothing of how its elements are laid out, which is
// judged here.
//
// The storage is decided where the value is made, and it's what every slot that holds the value reads,
// as #fsb6n82 found for a literal's tuple. A union slot is any member the value is assignable to, and
// narrowing can pick any of them, so every such container member must read the elements as they're
// stored, not one. An array literal is judged at the representation lowering built it with. Any other
// value is judged at its own type, the one it was stored as when it was made, a named one included:
// invariant-mutable lets a named number[] go where readonly (number | string)[] is held, since that slot
// can't write, but its reads still worked the numbers as boxes and segfaulted natively, and a
// Map<string, number> read through ReadonlyMap<string, number | string> printed undefined (#3vsp1ds).

// elementFitDepth bounds elementsSeenAs. A container reached no sooner is judged, so it fails closed.
const elementFitDepth = 16

// elementFitKey is what elementsSeenAs's answer at the top depends on, the memo's key: the value's
// type, the slot's, how a literal stored its elements, and whether it's a literal, whose elements are
// judged at their own sites. The walk reads nothing else, so one answer serves every site of a pair.
type elementFitKey struct {
	own, slot *checker.Type
	built     ir.Type
	shallow   bool
	// fresh is a value whose every object is made right there (freshObjectValue), whose scalar fields
	// are stored as the slot holds them, or an argument to a function a declaration file declares, whose
	// host reads it by its own code, never by a plain read through the slot (declaredCallArgument), so
	// fieldsSeenAs doesn't judge their scalar fields.
	fresh bool
	// literal is a function written right there with no result type of its own, whose results are values at the
	// slot's, judged where they're returned, so only what it takes is judged. One that writes its result type has
	// its returns judged against that, and never against the slot (Compiler on #v65r4d9).
	literal bool
	// bound is a type argument seen as its bound (typeArgumentsHeldOtherwise). A call through the bound hands a
	// function's parameter over as it is, where a view of the function itself stops first (sameKeeping).
	bound bool
}

// elementMismatch is where a container's elements are stored otherwise than a slot reads them: the two
// element types, or which side Adamic can't name a representation for, or neither when the walk went
// deeper than elementFitDepth.
type elementMismatch struct {
	stored, read *checker.Type
	held, as     ir.Type
	unnamed      string
	// field names the object field stored otherwise than the slot reads it (fieldsSeenAs), "" for a
	// container's elements.
	field string
	// parameter is a function's parameter handed a value otherwise than it takes one (functionsSeenAs).
	parameter bool
	// null is a null kept as the missing pointer and read out of a box, where that's undefined (nullReadAs).
	null bool
}

// elementsHeldOtherwise is the stop for the value made at node going into slot when a container in it
// stores its elements otherwise than a container slot reads them, or "". It's the one judgment, made where
// expression hands every lowered value to its slot (TestElementsHeldOtherwiseIsJudgedOnce).
func (lowering *lowering) elementsHeldOtherwise(node *ast.Node, slot *checker.Type) string {
	unwrapped := ast.SkipParentheses(node)
	var built ir.Type
	switch {
	case unwrapped.Kind == ast.KindArrayLiteralExpression:
		if len(unwrapped.AsArrayLiteralExpression().Elements.Nodes) == 0 || lowering.tupleType(unwrapped) != nil {
			// [] stores nothing to be read otherwise, and a tuple is stored as its own type's slots
			// (tupleLiteral), which the reads of it follow (#fsb6n82).
			return ""
		}
		// A literal's elements are stored as elementType builds them: the slot's, where that's an array
		// whose elements are boxed, or the literal's own. Each element is a value at its own slot, so
		// only the literal's own elements are judged here.
		element, elementTypeError := lowering.elementType(unwrapped)
		if elementTypeError != nil {
			// The literal lowered (expression judges a value only once it has), so elementType can't
			// restate how its elements were stored, and nothing shows they're read as they're held.
			return "a " +
				lowering.checker.TypeToString(lowering.checker.GetTypeAtLocation(unwrapped)) +
				" where " +
				lowering.checker.TypeToString(slot) +
				" goes, its elements stored in a way Adamic can't name here"
		}
		built = element
	case unwrapped.Kind == ast.KindObjectLiteralExpression && lowering.freshObjectLiteral(unwrapped):
		// A fresh object literal's fields are values at their own slots, each judged there.
		return ""
	}
	if !lowering.slotSet(unwrapped) && patternInitializer(unwrapped) {
		return ""
	}
	// In a generic body both are read as this instance makes them, so one caller's answer is never another's.
	own, reads := lowering.concrete(lowering.checker.GetTypeAtLocation(unwrapped)), lowering.concrete(slot)
	key := elementFitKey{
		own:     own,
		slot:    reads,
		built:   built,
		shallow: unwrapped.Kind == ast.KindArrayLiteralExpression,
		fresh:   lowering.freshObjectValue(unwrapped) || lowering.declaredCallArgument(unwrapped),
		literal: (unwrapped.Kind == ast.KindArrowFunction || unwrapped.Kind == ast.KindFunctionExpression) &&
			unwrapped.Type() == nil,
	}
	found := lowering.elementFit(key)
	if found == nil {
		return ""
	}
	return lowering.elementMismatchWords(
		"a "+lowering.checker.TypeToString(own)+" where "+lowering.checker.TypeToString(reads)+" goes",
		found,
	)
}

// elementFit is elementsSeenAs' answer for a key, walked once.
func (lowering *lowering) elementFit(key elementFitKey) *elementMismatch {
	if found, answered := lowering.elementFits[key]; answered {
		return found
	}
	lowering.fieldFitFresh, lowering.fieldFitLiteral, lowering.fieldFitBound = key.fresh, key.literal, key.bound
	found := lowering.elementsSeenAs(key.own, key.slot, key.built, key.shallow, 0, map[[2]*checker.Type]bool{})
	lowering.fieldFitFresh, lowering.fieldFitLiteral, lowering.fieldFitBound = false, false, false
	if lowering.elementFits == nil {
		lowering.elementFits = map[elementFitKey]*elementMismatch{}
	}
	lowering.elementFits[key] = found
	return found
}

// elementMismatchWords says how what a value holds is stored otherwise than it's read, after where the two meet.
func (lowering *lowering) elementMismatchWords(where string, found *elementMismatch) string {
	switch {
	case found.stored == nil:
		return where + ", its containers nested deeper than their elements are judged"
	case found.null:
		part := "a " + lowering.checker.TypeToString(found.stored) + " in it"
		if found.field != "" {
			part = "its field " + found.field + ", a " + lowering.checker.TypeToString(found.stored) + ","
		} else if found.parameter {
			part = "a " + lowering.checker.TypeToString(found.stored) + " handed to a function in it"
		}
		return where +
			": " +
			part +
			" keeps null as a missing reference, which means undefined where it's read as " +
			lowering.checker.TypeToString(found.read) +
			" (give it the slot's type where it's made, or copy it into one)"
	case found.parameter && found.unnamed != "":
		return where +
			": a function in it takes " +
			lowering.checker.TypeToString(found.read) +
			", and is handed a " +
			lowering.checker.TypeToString(found.stored) +
			", stored as each call's own type arguments make it"
	case found.parameter:
		return where +
			": a function in it takes " +
			lowering.checker.TypeToString(found.read) +
			", held as " +
			heldName(found.as) +
			", and is handed a " +
			lowering.checker.TypeToString(found.stored) +
			", held as " +
			heldName(found.held)
	case found.unnamed != "" && found.field != "":
		return where +
			": its field " +
			found.field +
			", a " +
			lowering.checker.TypeToString(found.stored) +
			", is stored as each caller's own type holds it, and read there as " +
			lowering.checker.TypeToString(found.read) +
			", held as " +
			heldName(found.as)
	case found.unnamed != "":
		return where +
			", with no representation Adamic can name for the " +
			found.unnamed +
			" elements (" +
			lowering.checker.TypeToString(found.stored) +
			" stored, read as " +
			lowering.checker.TypeToString(found.read) +
			")"
	}
	if found.field != "" {
		return where +
			": its field " +
			found.field +
			", a " +
			lowering.checker.TypeToString(found.stored) +
			", is stored as " +
			heldName(found.held) +
			" and read there as " +
			lowering.checker.TypeToString(found.read) +
			", held as " +
			heldName(found.as) +
			" (give it the slot's type where it's made, or copy its fields into one)"
	}
	return where +
		": its " +
		lowering.checker.TypeToString(found.stored) +
		" elements are stored as " +
		heldName(found.held) +
		" and read there as " +
		lowering.checker.TypeToString(found.read) +
		", held as " +
		heldName(found.as) +
		" (build it as the slot's type where it's made, or copy its elements into one)"
}

// patternInitializer is whether node is what a destructuring pattern takes apart, through parentheses,
// as const and a non-null assertion, the three tsc hands its contextual type through: the initializer of
// a variable declaration whose name is a binding pattern with no type of its own, or the right side of an
// assignment to an array or object literal pattern. tsc gives such a value the pattern's type as its
// contextual type, every element any ([any, any] for const [key, value] = entry) or the targets' declared
// types ([number | string, number | string] for [first, second] = tuple), but no slot holds the value at
// it: each element is read where the value is held and written into its own binding or target, which
// judges it there (#fsb6n82's swap). A non-null assertion takes only undefined and null from the value's
// type, never how its elements are stored, so const [specifier, mode] = memoizedReverseKeys.get(key)!
// (tsc's moduleNameResolver.ts) reads each element at the map's own tuple (#m5mfr6d). satisfies isn't
// walked: tsc gives its operand the satisfies type, not the pattern's. An annotated declaration's type
// is a slot its bindings read through, so it's still judged.
func patternInitializer(node *ast.Node) bool {
	value := node
	for value.Parent != nil {
		parent := value.Parent
		switch parent.Kind {
		case ast.KindParenthesizedExpression, ast.KindNonNullExpression:
			value = parent
			continue
		case ast.KindAsExpression:
			if as := parent.AsAsExpression(); as.Type.Kind == ast.KindTypeReference &&
				ast.IsIdentifier(as.Type.AsTypeReferenceNode().TypeName) &&
				as.Type.AsTypeReferenceNode().TypeName.Text() == "const" {
				value = parent
				continue
			}
		case ast.KindVariableDeclaration:
			declaration := parent.AsVariableDeclaration()
			return declaration.Initializer == value &&
				declaration.Type == nil &&
				ast.IsBindingPattern(declaration.Name())
		case ast.KindBinaryExpression:
			binary := parent.AsBinaryExpression()
			target := ast.SkipParentheses(binary.Left)
			return binary.OperatorToken.Kind == ast.KindEqualsToken &&
				binary.Right == value &&
				(target.Kind == ast.KindArrayLiteralExpression || target.Kind == ast.KindObjectLiteralExpression)
		}
		return false
	}
	return false
}

// elementsSeenAs finds, in a value of type stored seen as type viewed, a container whose elements (an
// array's, a map's keys and values, a set's) are stored otherwise than a container member of viewed that
// takes it reads them: at the top, or inside an element, a field or a dictionary's value, all the way
// down. built, when it's set, is how the top array stores its elements, and shallow leaves what's inside
// them to their own sites.
// Mutates: visited is the walk's record of the pairs it has judged, shared down the recursion so a type that
// holds itself ends the walk.
func (lowering *lowering) elementsSeenAs(
	stored *checker.Type,
	viewed *checker.Type,
	built ir.Type,
	shallow bool,
	depth int,
	visited map[[2]*checker.Type]bool,
) *elementMismatch {
	if stored == nil || viewed == nil || stored == viewed && built == 0 || visited[[2]*checker.Type{stored, viewed}] {
		return nil
	}
	if depth > elementFitDepth {
		if lowering.mentionsHeld(stored, []ir.Type{ir.Array, ir.Map}, 0, map[*checker.Type]bool{}) {
			return &elementMismatch{}
		}
		return nil
	}
	visited[[2]*checker.Type{stored, viewed}] = true
	for _, storedMember := range lowering.heldMembers(stored) {
		for _, viewedMember := range lowering.heldMembers(viewed) {
			if !lowering.checker.IsTypeAssignableTo(storedMember, viewedMember) {
				continue
			}
			inside, seen := lowering.containers(storedMember), lowering.containers(viewedMember)
			if len(inside) == 0 && len(seen) == 0 {
				if found := lowering.functionsSeenAs(storedMember, viewedMember, depth, visited); found != nil {
					return found
				}
				if found := lowering.heldLaterSeenAs(storedMember, viewedMember, depth, visited); found != nil {
					return found
				}
				if found := lowering.fieldsSeenAs(storedMember, viewedMember, depth, visited); found != nil {
					return found
				}
				continue
			}
			for _, container := range inside {
				for _, slot := range seen {
					if !lowering.sameContainer(container, slot) ||
						checker.IsTupleType(container) != checker.IsTupleType(slot) {
						// A tuple seen as an array has its own stop (tupleSeenAsArray).
						continue
					}
					storedArguments, viewedArguments := lowering.typeArguments(container), lowering.typeArguments(slot)
					for index := 0; index < len(storedArguments) && index < len(viewedArguments); index++ {
						literal := built != 0 && index == 0 && lowering.isArrayType(container)
						if storedArguments[index] == viewedArguments[index] && !literal {
							// One type is held one way, whatever it is.
							continue
						}
						if !literal &&
							storedArguments[index].Flags()&(checker.TypeFlagsNever|checker.TypeFlagsAny) != 0 {
							// A container of never holds no element to read otherwise (tsc's emptyArray, a
							// never[] seen as readonly (readonly number[])[]), and an any element is judged
							// where any meets a typed slot (lowering_any_relations.go), not here.
							continue
						}
						held, heldKnown := lowering.kept(storedArguments[index])
						if literal {
							held, heldKnown = built, true
						}
						as, asKnown := lowering.kept(viewedArguments[index])
						mismatch := &elementMismatch{
							stored: storedArguments[index],
							read:   viewedArguments[index],
							held:   held,
							as:     as,
						}
						switch {
						case !heldKnown:
							// Fails closed: a representation that can't be named can't be shown to match.
							mismatch.unnamed = "stored"
							return mismatch
						case !asKnown:
							mismatch.unnamed = "slot's"
							return mismatch
						case !elementReadAs(held, as):
							return mismatch
						case lowering.nullReadAs(storedArguments[index], held, as):
							mismatch.null = true
							return mismatch
						}
						if shallow {
							continue
						}
						if found := lowering.elementsSeenAs(
							storedArguments[index],
							viewedArguments[index],
							0,
							false,
							depth+1,
							visited,
						); found != nil {
							return found
						}
					}
				}
			}
		}
	}
	return nil
}

// functionsSeenAs is elementsSeenAs through a function's slots, for each signature it's seen as: what a call through
// the view hands each parameter is read as the function takes it, and what the function gives back is read as the
// view says. list.map(show), with show taking { readonly v: string | number }, hands it the list's own
// { readonly v: number } (#v65r4d9). How a slot itself is held, a number's own bits or a box, is sameKeeping's to
// judge, but for a type argument's. A generic function is read as the view's call instantiates it. A generic view
// hands over whatever each call's type arguments make of a parameter, so a plain function that reads a box anywhere
// in one stops, and a generic one is left alone, since its body is lowered for each call.
func (lowering *lowering) functionsSeenAs(
	stored *checker.Type,
	viewed *checker.Type,
	depth int,
	visited map[[2]*checker.Type]bool,
) *elementMismatch {
	given := lowering.checker.GetSignaturesOfType(stored, checker.SignatureKindCall)
	if len(given) == 0 {
		return nil
	}
	// A function's body reads what it's handed plainly, whoever calls it, and its own results aren't a literal's.
	fresh, literal := lowering.fieldFitFresh, lowering.fieldFitLiteral
	lowering.fieldFitFresh, lowering.fieldFitLiteral = false, false
	defer func() { lowering.fieldFitFresh, lowering.fieldFitLiteral = fresh, literal }()
	for _, view := range lowering.checker.GetSignaturesOfType(viewed, checker.SignatureKindCall) {
		var first *elementMismatch
		for _, function := range given {
			var found *elementMismatch
			if len(function.TypeParameters()) == 0 {
				found = lowering.functionSeenAs(function, view, literal, depth, visited)
			} else if len(view.TypeParameters()) == 0 {
				instance := instantiateSignatureInContextOf(lowering.checker, function, view, nil, nil)
				found = lowering.functionSeenAs(instance, view, literal, depth, visited)
			}
			if found == nil {
				first = nil
				break
			}
			if first == nil {
				first = found
			}
		}
		if first != nil {
			return first
		}
	}
	return nil
}

// functionSeenAs is functionsSeenAs for one signature and the one it's seen as.
func (lowering *lowering) functionSeenAs(
	function, view *checker.Signature,
	literal bool,
	depth int,
	visited map[[2]*checker.Type]bool,
) *elementMismatch {
	// nullableObjectViewHazard has judged the plain objects of a function handed over by itself, and knows the library
	// calls that convert one (nullableObjectAdaptedMapCallback).
	converted := depth == 0 && !lowering.fieldFitBound
	for position := range anyRelatedPositions(function, view) {
		handed := lowering.callableParameterTypeAt(view, position)
		taken := lowering.callableParameterTypeAt(function, position)
		if len(view.TypeParameters()) > 0 &&
			couldContainTypeVariables(lowering.checker, handed) &&
			lowering.mentionsHeld(taken, []ir.Type{ir.Union}, 0, map[*checker.Type]bool{}) {
			return &elementMismatch{stored: handed, read: taken, unnamed: "stored", parameter: true}
		}
		if lost := lowering.nullHanded(handed, taken, converted); lost != nil {
			lost.parameter = true
			return lost
		}
		if lowering.fieldFitBound {
			held, heldKnown := lowering.kept(handed)
			as, asKnown := lowering.kept(taken)
			if heldKnown && asKnown && as == ir.Union && !elementReadAs(held, as) {
				return &elementMismatch{stored: handed, read: taken, held: held, as: as, parameter: true}
			}
		}
		if found := lowering.elementsSeenAs(handed, taken, 0, false, depth+1, visited); found != nil {
			return found
		}
	}
	if literal {
		return nil
	}
	given, seen := lowering.checker.GetReturnTypeOfSignature(function), lowering.checker.GetReturnTypeOfSignature(view)
	if lost := lowering.nullHanded(given, seen, converted); lost != nil {
		return lost
	}
	return lowering.elementsSeenAs(
		given,
		seen,
		0,
		false,
		depth+1,
		visited,
	)
}

// heldLaterSeenAs is elementsSeenAs through a promise's value and a generator's, which whoever awaits or steps it
// reads as the slot says. One library type's arguments pair up with its own, in order.
func (lowering *lowering) heldLaterSeenAs(
	stored *checker.Type,
	viewed *checker.Type,
	depth int,
	visited map[[2]*checker.Type]bool,
) *elementMismatch {
	if !libraryReference(stored) || !libraryReference(viewed) || stored.Symbol() != viewed.Symbol() {
		return nil
	}
	given, seen := lowering.typeArguments(stored), lowering.typeArguments(viewed)
	for index := 0; index < len(given) && index < len(seen); index++ {
		if lost := lowering.nullHanded(given[index], seen[index], false); lost != nil {
			return lost
		}
		if found := lowering.elementsSeenAs(given[index], seen[index], 0, false, depth+1, visited); found != nil {
			return found
		}
	}
	return nil
}

// fieldsSeenAs is elementsSeenAs through an object's fields and a dictionary's values, where a container
// held in one is read through the other's. A library type holds only what its type arguments say, and a
// function's slots are functionsSeenAs' to judge.
func (lowering *lowering) fieldsSeenAs(
	stored *checker.Type,
	viewed *checker.Type,
	depth int,
	visited map[[2]*checker.Type]bool,
) *elementMismatch {
	if !lowering.structured(stored) ||
		!lowering.structured(viewed) ||
		len(lowering.checker.GetSignaturesOfType(viewed, checker.SignatureKindCall)) > 0 {
		return nil
	}
	if lowering.librarySymbol(viewed.Symbol()) && viewed.ObjectFlags()&checker.ObjectFlagsAnonymous == 0 {
		return nil
	}
	for _, field := range lowering.checker.GetPropertiesOfType(viewed) {
		if inside := lowering.checker.GetPropertyOfType(stored, field.Name()); inside != nil {
			// A field is stored as the object's own type holds it, and a plain read through viewed works it as
			// viewed holds it, with nothing between to convert: a number or a boolean stored as itself and read
			// as a union is read as a box it never was, and native faulted where Node printed the field
			// (#6gwzmjx: { kind, amount: 1 } passed as Held, whose readonly amount is number | string).
			// readonly lets the field widen, which says nothing of how it's laid out. A side whose
			// representation can't be named is left to the walks that judge it.
			// Only a slot read as a union's box is judged, by the one answer elementReadAs has for how it's stored: a
			// number, a boolean, or either beside undefined was never a box (#6gwzmjx, and Compiler on #gwy340q). A
			// boolean read as a maybe-boolean and a reference read as a union are other layouts, judged where
			// they're known (Node's option literals, a union's own arms). A type parameter this instance leaves
			// open may be a number to one caller, so it's no box either.
			storedField, viewedField := lowering.checker.GetTypeOfSymbol(
				inside,
			), lowering.checker.GetTypeOfSymbol(field)
			if as, asKnown := lowering.kept(viewedField); !lowering.fieldFitFresh &&
				storedField != viewedField &&
				asKnown &&
				as == ir.Union {
				held, heldKnown := lowering.kept(storedField)
				null := heldKnown && lowering.nullReadAs(storedField, held, as)
				if null ||
					heldKnown && !elementReadAs(held, as) ||
					!heldKnown && lowering.openInInstance(storedField) {
					mismatch := &elementMismatch{
						stored: storedField,
						read:   viewedField,
						held:   held,
						as:     as,
						field:  field.Name(),
						null:   null,
					}
					if !heldKnown {
						mismatch.unnamed = "stored"
					}
					return mismatch
				}
			}
			// A method's call is dispatched by its class, which converts each argument to what the method takes, so
			// only a function's own slots are a type argument's to judge.
			bound := lowering.fieldFitBound
			lowering.fieldFitBound = bound && field.Flags()&ast.SymbolFlagsMethod == 0
			found := lowering.elementsSeenAs(
				lowering.checker.GetTypeOfSymbol(inside),
				lowering.checker.GetTypeOfSymbol(field),
				0,
				false,
				depth+1,
				visited,
			)
			lowering.fieldFitBound = bound
			if found != nil {
				return found
			}
		}
	}
	for _, info := range lowering.checker.GetIndexInfosOfType(viewed) {
		for _, own := range lowering.checker.GetIndexInfosOfType(stored) {
			if own.KeyType() == info.KeyType() {
				if lost := lowering.nullHanded(
					own.ValueType(),
					info.ValueType(),
					lowering.fieldFitFresh,
				); lost != nil {
					return lost
				}
				if found := lowering.elementsSeenAs(
					own.ValueType(),
					info.ValueType(),
					0,
					false,
					depth+1,
					visited,
				); found != nil {
					return found
				}
			}
		}
	}
	return nil
}

// openInInstance reports whether a type is a type parameter the instance being lowered leaves open, or a union with
// one. Every caller shares that body, and how a field of one is stored is each caller's own.
func (lowering *lowering) openInInstance(proven *checker.Type) bool {
	concrete := lowering.concrete(proven)
	if concrete.Flags()&checker.TypeFlagsUnion != 0 {
		return slices.ContainsFunc(concrete.Types(), func(member *checker.Type) bool {
			return member.Flags()&checker.TypeFlagsInstantiable != 0
		})
	}
	return concrete.Flags()&checker.TypeFlagsInstantiable != 0
}

// freshObjectValue is whether every object node's value can be is made right there, as its slot holds it: an
// object literal tsc types fresh, a conditional's arms, both sides of || and ??, the right of && (its left's
// falsy arms hold no object to read), parentheses, and null or undefined. Anything else may be held
// elsewhere at its own type.
func (lowering *lowering) freshObjectValue(node *ast.Node) bool {
	unwrapped := ast.SkipParentheses(node)
	switch unwrapped.Kind {
	case ast.KindObjectLiteralExpression:
		return lowering.freshObjectLiteral(unwrapped)
	case ast.KindNullKeyword:
		return true
	case ast.KindIdentifier:
		return unwrapped.Text() == "undefined" &&
			lowering.valueSymbol(unwrapped) == lowering.checker.GetUndefinedSymbol()
	case ast.KindConditionalExpression:
		conditional := unwrapped.AsConditionalExpression()
		return lowering.freshObjectValue(conditional.WhenTrue) && lowering.freshObjectValue(conditional.WhenFalse)
	case ast.KindBinaryExpression:
		binary := unwrapped.AsBinaryExpression()
		switch binary.OperatorToken.Kind {
		case ast.KindAmpersandAmpersandToken:
			return lowering.freshObjectValue(binary.Right)
		case ast.KindBarBarToken, ast.KindQuestionQuestionToken:
			return lowering.freshObjectValue(binary.Left) && lowering.freshObjectValue(binary.Right)
		}
	}
	return false
}

// declaredCallArgument is whether node is an argument of a call whose resolved signature a declaration file
// declares (lib, the prelude, Node's types): the host reads what it's handed by its own code, by the
// value's own layout, as Node's option literals for writeFileSync, mkdirSync, rmSync and statSync agree.
func (lowering *lowering) declaredCallArgument(node *ast.Node) bool {
	if lowering.slotSet(node) {
		// A slot a caller set is what the value goes into, not the call's parameter (slotType).
		return false
	}
	site := node
	for site.Parent != nil && site.Parent.Kind == ast.KindParenthesizedExpression {
		site = site.Parent
	}
	if site.Parent == nil || site.Parent.Kind != ast.KindCallExpression && site.Parent.Kind != ast.KindNewExpression {
		return false
	}
	signature := lowering.checker.GetResolvedSignature(site.Parent)
	if signature == nil || signature.Declaration() == nil {
		return false
	}
	file := ast.GetSourceFileOfNode(signature.Declaration())
	return file != nil && file.IsDeclarationFile
}

// heldMembers is a type's members that can hold a value, a union's but null and undefined, or the type.
func (lowering *lowering) heldMembers(proven *checker.Type) []*checker.Type {
	if proven.Flags()&checker.TypeFlagsUnion == 0 {
		return []*checker.Type{proven}
	}
	var members []*checker.Type
	for _, member := range proven.Types() {
		if member.Flags()&(checker.TypeFlagsNull|checker.TypeFlagsUndefined) == 0 {
			members = append(members, member)
		}
	}
	return members
}

// elementReadAs reports whether an element stored as held reads correctly as as, with nothing to convert
// it (native's converted): the same, a number read as number | undefined, which packs undefined into a
// reserved NaN and every other number as itself, or a reference read as a union, whose box is the
// reference itself. A number or a boolean read as a union needs a box of its own, and a Weak is a handle.
func elementReadAs(held ir.Type, as ir.Type) bool {
	return held == as ||
		held == ir.Number && as == ir.MaybeNumber ||
		as == ir.Union && held.IsReference() && held != ir.Weak
}

// nullReadAs reports whether a stored type's null is lost where it's read as another holds it. A reference that may be
// null, an array or a function, say, is kept as its pointer, null the missing one, and a box's missing pointer is
// undefined, with null tagged apart. Nothing converts what's shared, so native read a null as undefined (#54r9nhp).
func (lowering *lowering) nullReadAs(stored *checker.Type, held, as ir.Type) bool {
	return as == ir.Union &&
		held != ir.Union &&
		held != ir.Weak &&
		held.IsReference() &&
		lowering.includesNull(stored)
}

// nullHanded is nullReadAs for a value a function takes or gives back, one read later or a dictionary's, or nil.
// converted is where a plain object's null is boxed on the way, or judged by another rule.
func (lowering *lowering) nullHanded(stored, read *checker.Type, converted bool) *elementMismatch {
	held, heldKnown := lowering.kept(stored)
	as, asKnown := lowering.kept(read)
	if !heldKnown || !asKnown || converted && held == ir.Object || !lowering.nullReadAs(stored, held, as) {
		return nil
	}
	return &elementMismatch{stored: stored, read: read, held: held, as: as, null: true}
}

// heldName names how an element is held, for a stop: a scalar by its type, a union as its box.
func heldName(held ir.Type) string {
	switch held {
	case ir.Union:
		return "a boxed union"
	case ir.Number, ir.Boolean, ir.String, ir.MaybeNumber, ir.MaybeBoolean:
		return typeName(held)
	}
	if held.IsReference() {
		return "a reference"
	}
	return typeName(held)
}
