package lower

import "github.com/microsoft/TypeScript/tsc/shim/checker"

// The proof contains checker types only, so refusals precede representation lowering of unknown
// operands. Concrete generic instantiations are proved again when they are lowered.
type castProof struct {
	structuralView bool
	interfaceView  bool
	field          string
	allowed        []*checker.Type
	classes        []*checker.Type
	construction   bool
	nodeArray      bool
	speculation    bool
	// brandMint is a cast that adds only phantom brand members (lowering_brand_mint.go): erased, and listed.
	brandMint *brandMint
	// overloadDefault is an `x as unknown as T` pair every overload proves (lowering_overload_default_cast.go):
	// erased, lowered as x.
	overloadDefault bool
	// absent is a member cast whose source holds undefined beside its tagged members and whose target
	// doesn't (absentArm): undefined is one more member, told by its own run-time test, so the cast
	// checks presence before the tag, and an undefined value fails the cast as a wrong tag does. It rests on
	// the tag being a field the checked view loads: a getter-backed tag stops first as "a getter in a checked
	// field contract" (Language's v03 on #ha4hbqt), so the absent test and the tag test can't disagree through
	// one. A source of one object beside undefined is the same check before that object's own interface
	// downcast, whose tag test interfaceCast words from the present object, as a cast that keeps nullish does.
	absent bool
	// present is a .ts cast that only removes undefined or null (presentCast): the presence check a non-null
	// assertion makes, and nothing after it.
	present bool
	// keepsNullish is a .ts cast that keeps its source's undefined or null and claims something of the rest
	// (keepsNullishCast): the other fields are the road castRoad found from the present source to the present
	// target, which runs only on a present value, and a nullish one passes through as itself.
	keepsNullish bool
	// overlap is a cast from a represented union to one object type that only overlaps it (overlapTarget): a
	// checked view of the target with no test at the cast (overlapViewCast).
	overlap bool
	// kindUnion is a cast from an open-kind interface to a union of kinded interfaces (kindUnionCast): a tag
	// test over the members' literals, then each member's checked view.
	kindUnion *kindUnion
	// untagged is a cast from a union no literal tag tells apart to a plain object or a union of them, each a
	// member or narrower (untaggedUnionArm): a checked view of the target with no test at the cast
	// (untaggedUnionCast).
	untagged bool
	// arrayArm is a cast from a union of arrays and other members to one side of it (arrayArmCast): Array.isArray
	// at the cast tells the sides apart (lowering_cast_array_side.go).
	arrayArm *arrayArm
	// dictionaryView is a cast from object to a dictionary of unknown values (dictionaryView,
	// lowering_cast_dictionary_view.go): a test at the cast that the value is a record whose values are references.
	dictionaryView bool
}

func castMembers(proven *checker.Type) []*checker.Type {
	if proven.Flags()&checker.TypeFlagsUnion != 0 {
		return proven.Types()
	}
	return []*checker.Type{proven}
}

func init() { refusalRules.register(1900, "castRefusal", (*lowering).castRefusal) }

// checksRoad is whether castRoadValue lowers the proof to a check: a view (overlap, untagged, structural or
// interface), a kind union's test, a tag test, or a class test. A proof that answers false is an upcast, which
// castRoadValue gives back as the value itself. It's the one list of castRoadValue's roads, read by castRoadValue's
// own fallback, by keepsNullishValue and by keptCheckDowncastRefusal, so a road added to castRoadValue is added here
// and every reader sees it (Compiler's one-list ask on #eg3krrp, after #ejthypb).
func (proof castProof) checksRoad() bool {
	return proof.overlap ||
		proof.untagged ||
		proof.kindUnion != nil ||
		proof.structuralView ||
		proof.interfaceView ||
		len(proof.allowed) > 0 ||
		len(proof.classes) > 0
}
