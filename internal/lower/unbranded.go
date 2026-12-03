package lower

import (
	"slices"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// A phantom brand has no run-time content, so a value of a phantom extension (phantomExtension: tsc's
// `interface SortedArray<T> extends Array<T> { " __sortedArrayBrand": undefined; }`) is held as its base
// (#gb0fqaa). Lowering asks whether a type is an array, and what its elements are, through isArrayType
// and elementTypeOfArray, which see a phantom extension as its base; nothing in lowering asks the checker
// directly (TestArrayQuestionsGoThroughUnbranded). The checker's own rules keep seeing the brand: a cast
// is judged on it (castProof, brandMintOf), and so is every observation of a brand member's presence,
// which is refused before any of this runs (phantom_array_presence.go, rulings.md:31).

// unbranded is `subjectType`'s base when `subjectType` is a phantom extension of an array, followed while that base is
// one too, or `subjectType`. Only an interface whose own members are all phantom is one: a real member, a method or an
// own index entry keeps `subjectType` as it is. Two more keep it, each failing closed to today's stop:
//   - A brand over anything but an array (a Map, an object): phantom_array_presence.go refuses the
//     presence observations of array brands only, and a brand is phantom only while those are refused
//     (rulings.md:31).
//   - A brand whose type arguments aren't its base's, as tsc's SortedArray<T> extends Array<T>'s are.
//     Lowering reads an array's elements off its type arguments in many places (a reference's
//     GetTypeArguments, behind an ObjectFlagsReference test), and those read the brand's own: a
//     `NumberBrand extends Array<number>` has none, and a `PairBrand<T> extends Array<[T, T]>` has T
//     where the base has [T, T]. A brand whose arguments are its base's reads the same there as its base.
//   - A brand with a member typed void: such a program fails closed under the void-container rule
//     (rulings.md, Oct 29), so it doesn't gain its base's layout here. The cast is erased all the same.
func (lowering *lowering) unbranded(subjectType *checker.Type) *checker.Type {
	base := subjectType
	for {
		next, members := lowering.phantomExtension(base)
		if next == nil {
			break
		}
		for _, member := range members {
			if lowering.voidBrandMember(base, member) {
				return subjectType
			}
		}
		base = next
	}
	if base == subjectType ||
		!lowering.checker.IsArrayType(base) ||
		subjectType.ObjectFlags()&checker.ObjectFlagsReference == 0 ||
		!slices.Equal(lowering.checker.GetTypeArguments(subjectType), lowering.checker.GetTypeArguments(base)) {
		return subjectType
	}
	return base
}

// voidBrandMember is whether brand's member name is typed void, or a union holding void, as
// phantomBrandMember reads a member's type.
func (lowering *lowering) voidBrandMember(brand *checker.Type, name string) bool {
	property := lowering.checker.GetPropertyOfType(brand, name)
	if property == nil {
		return false
	}
	proven := lowering.checker.GetTypeOfSymbol(property)
	if proven.Flags()&checker.TypeFlagsUnion != 0 {
		return slices.ContainsFunc(
			proven.Types(),
			func(part *checker.Type) bool { return part.Flags()&checker.TypeFlagsVoid != 0 },
		)
	}
	return proven.Flags()&checker.TypeFlagsVoid != 0
}

// isArrayType is the checker's array test (Array or ReadonlyArray) of `subjectType` held as its base.
func (lowering *lowering) isArrayType(subjectType *checker.Type) bool {
	return lowering.checker.IsArrayType(lowering.unbranded(subjectType))
}

// elementTypeOfArray is the checker's element type of `subjectType` held as its base.
func (lowering *lowering) elementTypeOfArray(subjectType *checker.Type) *checker.Type {
	array := subjectType
	if picked := lowering.pickedArray(subjectType); picked != nil {
		array = picked
	}
	return lowering.checker.GetElementTypeOfArrayType(lowering.unbranded(array))
}

// pickedArray is the array behind `Pick<A[], K>` when every key in K is one of the methods Array declares,
// or nil. tsc's JSON helpers take their errors as `Pick<DiagnosticWithLocation[], "push">`, adaptation 71's
// narrowing, and every caller hands the array itself, so the Pick is held as that array and its methods are
// the array's own (#kr1v0tn A, Lower's ruling). It's the only doorway: representation holds such a Pick as
// ir.Array, and elementTypeOfArray reads its elements, so an Array method call lowers on it. isArrayType and
// unbranded never see through it, since 35 readers pair isArrayType with the checker's own GetTypeArguments,
// which a mapped type has none of (optional_widening.go panicked so, J-e6bdjfj). A Pick is structural, so an
// object or a class instance with a push method fits its type too; each stops where it goes into the slot
// held as an array, as any object handed to an array does. Any key that isn't an Array method (length,
// an index, a key of something else), and a Pick of anything but an array, keeps the Pick a mapped object,
// held as today.
func (lowering *lowering) pickedArray(subjectType *checker.Type) *checker.Type {
	pick := subjectType.Alias()
	if pick == nil ||
		pick.Symbol().Name != "Pick" ||
		!lowering.librarySymbol(pick.Symbol()) ||
		len(pick.TypeArguments()) != 2 {
		return nil
	}
	array, keys := pick.TypeArguments()[0], pick.TypeArguments()[1]
	if !lowering.isArrayType(array) {
		return nil
	}
	names := []*checker.Type{keys}
	if keys.Flags()&checker.TypeFlagsUnion != 0 {
		names = keys.Types()
	}
	for _, name := range names {
		if name.Flags()&checker.TypeFlagsStringLiteral == 0 {
			return nil
		}
		text, isText := name.AsLiteralType().Value().(string)
		if !isText {
			return nil
		}
		property := lowering.checker.GetPropertyOfType(array, text)
		if property == nil || property.Flags&ast.SymbolFlagsMethod == 0 || !lowering.librarySymbol(property) {
			return nil
		}
	}
	return array
}
