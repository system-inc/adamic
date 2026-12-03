package lower

import (
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
)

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
	// brandMint is a cast that adds only phantom brand members (brand_mint.go): erased, and listed.
	brandMint *brandMint
	// overloadDefault is an `x as unknown as T` pair every overload proves (overload_default_cast.go):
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
	// at the cast tells the sides apart (cast_array_side.go).
	arrayArm *arrayArm
	// dictionaryView is a cast from object to a dictionary of unknown values (dictionaryView,
	// cast_dictionary_view.go): a test at the cast that the value is a record whose values are references.
	dictionaryView bool
}

// castRepair is the fix a refused cast names, by file kind. In .a a cast to a union member is refused too
// (keptCheckDowncastRefusal), so .a narrows by the tag; .ts keeps the checked member cast.
func (lowering *lowering) castRepair(node *ast.Node) string {
	if strings.HasSuffix(lowering.program.FileName(ast.GetSourceFileOfNode(node)), ".a") {
		return "use a proven upcast, narrow a discriminated union by its tag (`if (shape.kind !== 'Circle') panic('why')`), downcast along nominal class ancestry, or move the file to `.ts`, where a member cast is checked (adamic/no-unchecked-cast)"
	}
	return "use a proven upcast, cast a discriminated object union with unique literal or enum tags to members or a sub-union, or downcast along nominal class ancestry (adamic/no-unchecked-cast)"
}

func (lowering *lowering) castAssignable(source, target *checker.Type) bool {
	return lowering.castAssignableAt(nil, source, target)
}

// castAssignableAt is castAssignable for the value at operand: its widening is judged as at any slot,
// so a fresh literal ([]) held by nothing else relates by its own elements (freshOrWidened). A nil
// operand is a type with no value behind it, judged by widened alone. One list of rules for both, so a
// rule added to one can't miss the other (Lower's should on #yth65gz).
func (lowering *lowering) castAssignableAt(operand *ast.Node, source, target *checker.Type) bool {
	if !lowering.classAssignable(source, target) || !lowering.enumAssignable(source, target) {
		return false
	}
	if operand != nil {
		if lowering.freshOrWidened(operand, source, target) != nil {
			return false
		}
	} else if lowering.widened(source, target, map[[2]*checker.Type]bool{}) != nil {
		return false
	}
	// Two walks guard an optional field a view hides. A value at a cast (an operand) is judged by
	// optionalRelationFailure with the operand as its origin, which follows containers and judges an
	// object literal written there exactly: a missing optional field is absent, unless it spreads. The
	// castOptionalFields walk, over every member, misjudges such a value (measured on Golem and Cloud,
	// #yth65gz): it refused a T[] seen as ReadonlyArray<T> by the array's lib members, and a { a: 1 }
	// missing an optional b. So it's skipped for an array seen as an array and for an object literal,
	// where optionalRelationFailure is the judge. A type with no value (castAssignable) keeps both.
	if !(operand != nil && (lowering.arrayLikeType(source) && lowering.arrayLikeType(target) ||
		ast.SkipParentheses(operand).Kind == ast.KindObjectLiteralExpression)) {
		if !lowering.castOptionalFields(source, target, map[[2]*checker.Type]bool{}) {
			return false
		}
	}
	return lowering.optionalRelationFailure(source, target, operand, map[[2]*checker.Type]bool{}) == ""
}

// arrayLikeType is whether a type is an array, mutable or readonly, by the checker's own test. A cast is
// judged on the brand, so a phantom extension isn't one here, though lowering holds it as its base
// (unbranded.go): this asks the checker directly, and keeps isLibraryType's unbranding off the brand.
func (lowering *lowering) arrayLikeType(proven *checker.Type) bool {
	if base, _ := lowering.phantomExtension(proven); base != nil {
		return false
	}
	return lowering.checker.IsArrayType(proven) || lowering.isLibraryType(proven, "ReadonlyArray")
}

// A structural view can hide an optional field of an incompatible type. Assignability permits
// adding that field back, but a cast cannot prove what the hidden field holds. Follow nested
// readonly views and callable results too; nominal class construction already proves its fields.
// Mutates: seen holds the pairs on the walk's path, each marked going in and deleted coming out, so the caller's
// set comes back as it went in.
func (lowering *lowering) castOptionalFields(source, target *checker.Type, seen map[[2]*checker.Type]bool) bool {
	pair := [2]*checker.Type{source, target}
	if source == target || seen[pair] || isClassInstance(target) {
		return true
	}
	seen[pair] = true
	defer delete(seen, pair)
	if source.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range source.Types() {
			if !lowering.castOptionalFields(member, target, seen) {
				return false
			}
		}
		return true
	}
	if target.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range target.Types() {
			if lowering.checker.IsTypeAssignableTo(source, member) &&
				lowering.castOptionalFields(source, member, seen) {
				return true
			}
		}
		return false
	}
	if !lowering.structured(source) || !lowering.structured(target) {
		return true
	}
	from, to := lowering.checker.GetSignaturesOfType(
		source,
		checker.SignatureKindCall,
	), lowering.checker.GetSignaturesOfType(target, checker.SignatureKindCall)
	if len(from) == 1 && len(to) == 1 {
		if !lowering.castOptionalFields(
			lowering.checker.GetReturnTypeOfSignature(from[0]),
			lowering.checker.GetReturnTypeOfSignature(to[0]),
			seen,
		) {
			return false
		}
		for index, parameter := range to[0].Parameters() {
			if index < len(from[0].Parameters()) && !lowering.castOptionalFields(
				lowering.checker.GetTypeOfSymbol(parameter),
				lowering.checker.GetTypeOfSymbol(from[0].Parameters()[index]),
				seen,
			) {
				return false
			}
		}
		return true
	}
	if source.Flags()&checker.TypeFlagsObject != 0 &&
		target.Flags()&checker.TypeFlagsObject != 0 &&
		source.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
		target.ObjectFlags()&checker.ObjectFlagsReference != 0 {
		fromArguments, toArguments := lowering.checker.GetTypeArguments(
			source,
		), lowering.checker.GetTypeArguments(target)
		for index, argument := range toArguments {
			if index < len(fromArguments) && !lowering.castOptionalFields(fromArguments[index], argument, seen) {
				return false
			}
		}
	}
	for _, property := range lowering.checker.GetPropertiesOfType(target) {
		inside := lowering.checker.GetPropertyOfType(source, property.Name)
		if inside == nil {
			if property.Flags&ast.SymbolFlagsOptional != 0 {
				return false
			}
			continue
		}
		if !lowering.castOptionalFields(
			lowering.checker.GetTypeOfSymbol(inside),
			lowering.checker.GetTypeOfSymbol(property),
			seen,
		) {
			return false
		}
	}
	return true
}

// unbrandedCastSource is the source a cast's road is judged on (Compiler's ruling on #eg3krrp, engine 1's first
// shape on #db79g62): each member not assignable to target that phantomExtension names as a phantom over a base held
// at the member's own representation reads as that base, down its brand chain (tsc's LeftHandSideExpression to
// UpdateExpression to ... to Node). A phantom brand holds no field at run time, so a value held as Expression is the
// Node it extends, and a cast from that Node is checked at least as hard: unbranding only widens what the road may
// assume. A member assignable to target keeps its brand, so a cast that only removes undefined or null stays
// presentCast's (`Expression | undefined` as Expression). A brand over a base held otherwise stays, since reading it as
// its base would change which road reads the storage. The road sees this source; the target, the cast's stop words,
// castValue's message and every rule after the cast see the types as written. interfaceCast, handed the road's
// source, words its own run-time failure and its vacuous-tag refusal from it, so those name the base (#nsmg5k0).
// Its view registers over the base too, so a read of a brand's own name would be checked: none is read. A member
// phantomExtension doesn't name, such as tsc's Declaration, which declares symbol beside its brand, keeps its type.
func (lowering *lowering) unbrandedCastSource(source, target *checker.Type) *checker.Type {
	members := castMembers(source)
	changed := false
	kept := make([]*checker.Type, 0, len(members))
	for _, member := range members {
		if !lowering.checker.IsTypeAssignableTo(member, target) {
			// A chain is as long as its interfaces; the bound only fails closed, leaving a deeper member branded.
			for depth := 0; depth < 16; depth++ {
				base, _ := lowering.phantomExtension(member)
				if base == nil {
					break
				}
				of, known := lowering.representation(member)
				baseOf, baseKnown := lowering.representation(base)
				if !known || !baseKnown || of != baseOf {
					break
				}
				member = base
				changed = true
			}
		}
		kept = append(kept, member)
	}
	if !changed {
		return source
	}
	if len(kept) == 1 {
		return kept[0]
	}
	return lowering.checker.GetUnionType(kept)
}

// intersectionViewTarget is whether a cast to an intersection takes castRoad's structural view (engine 1's second
// shape, Adamic's ruling on #db79g62). An intersection of plain objects has one property set, the checker's, so a view
// that checks every read against it is exactly as sound as one object's view. Its premises:
//  1. every member is a plain view object (plainViewObject), so no class, callable, index, array, tuple or phantom
//     brand, and no type parameter, which is no object;
//  2. the view reads the checker's merged properties, never one member's declaration, and so does its optionality
//     (premise 6): a field one member requires is required;
//  3. the view-site rule doesn't refuse the cast's view (viewCastRefusal): tsc's merge makes a field writable when any
//     member is, so a write through the view to a field the source holds readonly is judged as readonly made writable,
//     and such a cast keeps its stop (Language's must). castRefusal's view-site rule (1900) refuses it on its own too,
//     so the must is held twice, and the arm never turns its own cast from NotYet into Refused;
//  5. a merged property the checker types never, where members disagree on a field, can't be held by any value, so the
//     cast is refused at the cast, naming the field.
//
// Premise 4, no new run-time mechanism, is the structural view's own: its reads are the plain view's checks. An
// intersection tsc reduces to never, such as two literal tags that can't meet, never takes the arm: tsc lists no
// property of it, so premise 5 couldn't see it and the view would check nothing, a cast to never no value can hold
// (#4a97jgf, measured: main stops it at the cast, and the arm without this test let it past castProof). It keeps main's
// stop. The reduction, premise 1 and premise 5's field are viewableIntersection's, which kindUnionCast asks of a
// union member too.
func (lowering *lowering) intersectionViewTarget(node *ast.Node, target *checker.Type) (bool, error) {
	ok, neverField := lowering.viewableIntersection(target)
	if !ok {
		return false, nil
	}
	if neverField != nil {
		return false, &Refused{Where: lowering.program.Where(node), What: "a cast to " +
			lowering.checker.TypeToString(target) +
			", whose field " +
			neverField.Name +
			" its members type so differently that no value holds it", Fix: lowering.castRepair(node)}
	}
	return lowering.viewCastRefusal(node) == nil, nil
}

// viewableIntersection is whether intersection is one a checked view reads as one object, by the checker's merged
// properties, and the first of those properties the checker types never (#sm4tzrn): one judgment shared by a cast to
// the intersection (intersectionViewTarget) and a kind union holding it as a member (kindUnionCast), so the two roads
// can't drift on what an intersection of plain objects is. It asks more than view_lazy.go's plainObjectIntersection,
// the view family test l.view makes of every intersection: that one asks what a view can describe, this one whether a
// cast may be believed through it. ok is false for an intersection tsc reduces to never, asked first, since tsc lists
// no property of it and the field test below would pass it with nothing to check; and for one with a member that isn't
// a plain view object (plainViewObject), a type parameter among them. neverField is asked only where ok holds, and nil
// where every merged property holds some value: a field the members type apart holds none, and each caller says what
// that means for its own cast.
func (lowering *lowering) viewableIntersection(intersection *checker.Type) (ok bool, neverField *ast.Symbol) {
	if enumTagReducedType(lowering.checker, intersection).Flags()&checker.TypeFlagsNever != 0 {
		return false, nil
	}
	for _, member := range intersection.Types() {
		if !lowering.plainViewObject(member) {
			return false, nil
		}
	}
	for _, property := range lowering.checker.GetPropertiesOfType(intersection) {
		if lowering.checker.GetTypeOfSymbol(property).Flags()&checker.TypeFlagsNever != 0 {
			return true, property
		}
	}
	return true, nil
}

func castMembers(proven *checker.Type) []*checker.Type {
	if proven.Flags()&checker.TypeFlagsUnion != 0 {
		return proven.Types()
	}
	return []*checker.Type{proven}
}

// castRefusal refuses a cast the runtime can't check, and records a checked one in
// l.refusal.checkedCasts, and an overlap or structural view in l.refusal.viewCasts, for
// stringWideningRefusal (3100).
func (lowering *lowering) castRefusal(node *ast.Node) error {
	// An allocator getter's cast to any is admitted only as a road to a new's callee, which only the lowered
	// program shows: its refusal is kept, and given back where checkFunctionConstructorRoads finds the road
	// doesn't close (#837zjkt, function_constructor.go).
	if node.Kind == ast.KindAsExpression && lowering.allocatorGetterCast(node) != nil {
		stop := lowering.erasedWritableViewCast(node)
		if stop == nil {
			_, stop = lowering.castProofAt(node, true)
		}
		if stop != nil {
			lowering.deferAnyRoad(node, stop, true)
		}
		return nil
	}
	if node.Kind == ast.KindAsExpression && lowering.processPath(node.AsAsExpression().Expression) == "" {
		if erasedWritableViewCastError := lowering.erasedWritableViewCast(node); erasedWritableViewCastError != nil {
			return erasedWritableViewCastError
		}
		proof, castProofAtError := lowering.castProofAt(node, true)
		if castProofAtError != nil {
			return castProofAtError
		}
		// Every road checksRoad lists (cast.go), and the array arm castValue takes before castRoadValue, lands in one
		// of the two maps below: a check the runtime makes (checkedCasts) or a view (viewCasts). A road added to
		// checksRoad joins one of them here too, or the unchecked-widening rule never judges it (Lower's should on
		// #eg3krrp).
		if proof.interfaceView ||
			len(proof.allowed) > 0 ||
			len(proof.classes) > 0 ||
			proof.kindUnion != nil ||
			proof.arrayArm != nil {
			if lowering.refusal.checkedCasts == nil {
				lowering.refusal.checkedCasts = map[*ast.Node]bool{}
			}
			lowering.refusal.checkedCasts[node] = true
		}
		// An untagged union's cast is a view cast too: its write judgment walks past its tag, which its own test
		// checks at the cast (untaggedWidening), so the unchecked-widening rule judges it past the slots its view
		// checks (viewCastRefusal), never as a plain widening that would refuse the open kind it tests (#qxt10dd).
		if proof.overlap || proof.structuralView || proof.untagged {
			if lowering.refusal.viewCasts == nil {
				lowering.refusal.viewCasts = map[*ast.Node]bool{}
			}
			lowering.refusal.viewCasts[node] = true
		}
	}
	return nil
}

func init() { refusalRules.register(1900, "castRefusal", (*lowering).castRefusal) }

func (lowering *lowering) castProof(node *ast.Node) (castProof, error) {
	return lowering.castProofAt(node, false)
}

func (lowering *lowering) castProofAt(node *ast.Node, beforeRelationViews bool) (castProof, error) {
	as := node.AsAsExpression()
	if as.Type.Kind == ast.KindTypeReference &&
		ast.IsIdentifier(as.Type.AsTypeReferenceNode().TypeName) &&
		as.Type.AsTypeReferenceNode().TypeName.Text() == "const" {
		return castProof{}, nil
	}
	source := lowering.concrete(lowering.checker.GetTypeAtLocation(as.Expression))
	target := lowering.concrete(lowering.checker.GetTypeAtLocation(node))
	if lowering.phantomCast(source, target) {
		return castProof{}, nil
	}
	// A value the host audit models as never is never had, so its cast has nothing to check, whatever
	// the operand's declared any says (host-any.md's Modelled rows).
	if lowering.hostModelledNever(as.Expression) {
		return castProof{}, nil
	}
	operand, from := lowering.mintOperand(as)
	if mint := lowering.brandMintOf(operand, from, target); mint != nil {
		return castProof{brandMint: mint}, lowering.brandMintRefusal(node, target, mint)
	}
	// The road is judged on the source with its phantom members unbranded (unbrandedCastSource), while every exit
	// that finds none names its branch, and castStop words it (cast_stop.go), from the source and target as
	// written, undefined included, so an absent arm's cast reads as the program spelled it.
	written := source
	source = lowering.unbrandedCastSource(source, target)
	stop := func(cause castCause, field string) error {
		return lowering.castStop(node, cause, written, target, field)
	}
	inner := ast.SkipParentheses(as.Expression)
	if inner.Kind == ast.KindAsExpression &&
		lowering.checker.GetTypeAtLocation(inner).Flags()&checker.TypeFlagsUnknown != 0 {
		if lowering.overloadDefaultPair(node) {
			return castProof{overloadDefault: true}, nil
		}
		// The pair's words name the innermost value, which is what the program has.
		return castProof{}, lowering.castStop(
			node,
			castDouble,
			lowering.concrete(lowering.checker.GetTypeAtLocation(inner.AsAsExpression().Expression)),
			target,
			"",
		)
	}
	if source.Flags()&checker.TypeFlagsAny != 0 || target.Flags()&checker.TypeFlagsAny != 0 {
		return castProof{}, stop(castAny, "")
	}
	if lowering.captureFreeSplit(as.Expression, target) {
		return castProof{}, nil
	}
	if lowering.speculativeCast(node) {
		return castProof{speculation: true}, nil
	}
	if lowering.nodeArrayCast(node) {
		return castProof{nodeArray: true}, nil
	}
	if lowering.constructionCast(node) {
		return castProof{construction: true}, nil
	}
	members, targets := castMembers(source), castMembers(target)
	allClasses := true
	for _, member := range append(append([]*checker.Type{}, members...), targets...) {
		allClasses = allClasses && isClassInstance(member)
	}
	var upcastFailure error
	// A structural assignability result is only an upcast candidate. Nominal
	// downcasts may also look assignable, but still need their runtime identity check.
	if lowering.checker.IsTypeAssignableTo(source, target) ||
		lowering.checker.IsTypeAssignableTo(lowering.checker.GetWidenedType(source), target) {
		provenRelationError := lowering.provenRelation(node, as.Expression, lowering.checker.GetTypeAtLocation(node))
		if provenRelationError == nil {
			return castProof{}, nil
		}
		rawSource, rawTarget := lowering.checker.GetTypeAtLocation(
			as.Expression,
		), lowering.checker.GetTypeAtLocation(node)
		optionalFallthrough := !allClasses &&
			lowering.checkedAssertionSource(node) &&
			lowering.optionalOnlyRelationFailure(as.Expression, rawTarget)
		if optionalFallthrough {
			// The ordinal 1900 walk defers this relation to rule 3300. Lowering needs its recorded view.
			if beforeRelationViews {
				return castProof{}, nil
			}
			if requireOptionalCastViewError := lowering.requireOptionalCastView(
				node,
				as.Expression,
				rawSource,
				rawTarget,
				target,
			); requireOptionalCastViewError != nil {
				return castProof{}, requireOptionalCastViewError
			}
		} else {
			if reason, ok := provenRelationError.(*Refused); ok {
				reason.Fix += "; " + lowering.castRepair(node)
			}
			if !allClasses ||
				lowering.optionalRelationFailure(
					rawSource,
					rawTarget,
					as.Expression,
					map[[2]*checker.Type]bool{},
				) != "" ||
				lowering.freshOrWidened(as.Expression, rawSource, rawTarget) != nil {
				return castProof{}, provenRelationError
			}
			upcastFailure = provenRelationError
		}
	}

	if !allClasses && lowering.checker.IsTypeAssignableTo(source, target) {
		if refuseWideningError := lowering.refuseWidening(node); refuseWideningError != nil {
			if reason, ok := refuseWideningError.(*Refused); ok {
				reason.Fix += "; " + lowering.castRepair(node)
			}
			return castProof{}, refuseWideningError
		}
	}
	if allClasses {
		for _, wanted := range targets {
			related := false
			for _, member := range members {
				if lowering.castAssignable(wanted, member) &&
					lowering.nominalAncestor(wanted, member, map[[2]*checker.Type]bool{}) {
					if !lowering.classCastArguments(member, wanted) {
						return castProof{}, stop(castClassArguments, "")
					}
					related = true
				}
				// An erased identity cannot distinguish incompatible arguments of the same
				// generic class, even if another source member provides a valid ancestor.
				if lowering.classView(member, lowering.classNodeFor(wanted)) != nil &&
					!lowering.nominalAncestor(member, wanted, map[[2]*checker.Type]bool{}) {
					return castProof{}, stop(castClassArguments, "")
				}
			}
			if !related {
				if upcastFailure != nil {
					return castProof{}, upcastFailure
				}
				return castProof{}, stop(castClassAncestry, "")
			}
		}
		return castProof{classes: targets}, nil
	}
	// Where the stop below would be castArrayArm, Array.isArray at the cast may decide it.
	if arm := lowering.arrayArmCast(source, target); arm != nil {
		return castProof{arrayArm: arm}, nil
	}
	// object with undefined beside it, cast to a dictionary of unknown values that keeps undefined, is the checked
	// dictionary view, taken where unionCastCause would answer castIndexSignature: absentArm wants two members beside
	// undefined, or one beside a target that is a plain object, which a dictionary isn't. dictionaryView's own tests
	// come first, since they turn away nearly every cast before the cause is asked.
	if source.Flags()&checker.TypeFlagsUnion != 0 &&
		lowering.dictionaryView(node, source, target) &&
		lowering.unionCastCause(members, target) == castIndexSignature {
		return castProof{dictionaryView: true}, nil
	}
	if present := lowering.absentArm(source, target); present != nil {
		if present.Flags()&checker.TypeFlagsUnion != 0 {
			proof, unionMemberProofError := lowering.unionMemberProof(node, present, target, stop)
			proof.absent = unionMemberProofError == nil
			return proof, unionMemberProofError
		}
		// One object beside undefined takes castRoad's road for that object alone (`node as SourceFile` of a
		// `Node | undefined`, cause K of #eg3krrp), and only where that road is the interface downcast its tag
		// proves. Any other road, or a stop on that one, leaves the cast to the stop it had, so a view's own refusal
		// never replaces a NotYet. Only in .ts: .a refuses the checked downcast (keptCheckDowncastRefusal), and the
		// narrowing it would offer an interface view doesn't read the tag through ?., so .a keeps main's refusal.
		if lowering.checkedAssertionSource(node) {
			if proof, castRoadError := lowering.castRoad(
				node,
				present,
				target,
				stop,
			); castRoadError == nil && proof.interfaceView {
				proof.absent = true
				return proof, nil
			}
		}
	}
	if lowering.presentCast(node, source, target) {
		return castProof{present: true}, nil
	}
	// The inner road is found from the present types, but stop words it on the cast as written, so a pair with
	// no road names its own cause (an untagged union, a sideways view) rather than the undefined it keeps,
	// which is no longer what stops it. interfaceCast and kindUnionCast word a vacuous tag from the types
	// they're given, so that refusal, and interfaceCast's failure at run time, name the present types.
	if lowering.keepsNullishCast(node, source, target) {
		proof, castRoadError := lowering.castRoad(
			node,
			lowering.checker.GetNonNullableType(source),
			lowering.checker.GetNonNullableType(target),
			stop,
		)
		proof.keepsNullish = castRoadError == nil
		return proof, castRoadError
	}
	return lowering.castRoad(node, source, target, stop)
}

// castRoad is the road castProof finds once the cast's operand has had its say: one object's tag, a kind
// union, a structural view, or a union's tag over its members. It reads only the types it's given and node
// for the cast's file and place, never node's operand, so a composed cast can run it from types that aren't
// the operand's own (a cast that keeps nullish, run on its present members, #b5w3ycg). stop words a branch
// that finds no road, as unionMemberProof's does, with the cast's own source and target.
func (lowering *lowering) castRoad(
	node *ast.Node,
	source, target *checker.Type,
	stop func(castCause, string) error,
) (castProof, error) {
	if source.Flags()&checker.TypeFlagsUnion == 0 {

		// A proof's view is no view: neither its origin nor its contract's getters outlive it.
		origins, getters := len(lowering.result.ViewOrigins), len(lowering.contractGetters)
		defer func() {
			lowering.result.ViewOrigins = lowering.result.ViewOrigins[:origins]
			lowering.contractGetters = lowering.contractGetters[:getters]
		}()
		if checked, interfaceCastError := lowering.interfaceCast(
			node,
			ir.Read{Of: ir.Object},
			source,
			target,
		); checked != nil || interfaceCastError != nil {
			proof := castProof{interfaceView: checked != nil}
			// The tag the view tests, which .a's refusal names in the narrowing it offers.
			if cast, isCast := checked.(ir.CheckedCast); isCast {
				proof.field = cast.Field
			}
			return proof, interfaceCastError
		}
		if cast, kindUnionCastError := lowering.kindUnionCast(
			node,
			source,
			target,
		); cast != nil || kindUnionCastError != nil {
			return castProof{kindUnion: cast}, kindUnionCastError
		}
		from, fromKnown := lowering.representation(source)
		to, toKnown := lowering.representation(target)
		// An intersection of plain objects is one object's view of the checker's merged properties (engine 1's second
		// shape, Adamic's ruling on #db79g62, amending rulings.md's descriptor row): intersectionViewTarget's premises.
		viewTarget := target.Flags()&checker.TypeFlagsObject != 0
		if !viewTarget && target.Flags()&checker.TypeFlagsIntersection != 0 {
			ok, intersectionViewTargetError := lowering.intersectionViewTarget(node, target)
			if intersectionViewTargetError != nil {
				return castProof{}, intersectionViewTargetError
			}
			viewTarget = ok
		}
		if source.Flags()&checker.TypeFlagsObject != 0 &&
			viewTarget &&
			fromKnown &&
			toKnown &&
			from == ir.Object &&
			to == ir.Object &&
			!isClassInstance(target) &&
			lowering.checker.IsTypeAssignableTo(target, source) &&
			lowering.widened(target, source, map[[2]*checker.Type]bool{}) == nil &&
			len(lowering.checker.GetIndexInfosOfType(target)) == 0 {
			return castProof{structuralView: true}, nil
		}

		cause, detail := lowering.objectCastCause(source, target), ""
		if cause == castIndexSignature && lowering.dictionaryView(node, source, target) {
			return castProof{dictionaryView: true}, nil
		}
		switch cause {
		case castUnionTarget, castWidenedMember, castIntersectionMember:
			cause, detail = lowering.unionTargetCause(source, lowering.checker.GetNonNullableType(target))
			// One plain object cast to a union target no literal tag tells apart (`type as ObjectFlagsType` of a
			// Type, cause U of #eg3krrp) is union target (a)'s view, the source taken as the union's one member
			// (Compiler's ruling, rulings.md:18). Only where unionTargetCause found no intersection member and no
			// member widening a field the source writes, and only where the arm's own tests pass; otherwise the
			// cast keeps the stop it had.
			if cause == castUnionTarget &&
				lowering.untaggedUnionArm(node, source, target, []*checker.Type{source}, castMembers(target)) {
				return castProof{untagged: true}, nil
			}
		case castWidenedTarget:
			detail = lowering.widenedWords(lowering.checker.GetNonNullableType(target), source)
		case castFieldRefinement:
			detail = lowering.refinedField(source, lowering.checker.GetNonNullableType(target))
		}
		return castProof{}, stop(cause, detail)
	}
	if _, objectWrite := lowering.unionMemberWriteGate(source); objectWrite {
		if cast, kindUnionCastError := lowering.kindUnionCast(
			node,
			source,
			target,
		); cast != nil || kindUnionCastError != nil {
			return castProof{kindUnion: cast}, kindUnionCastError
		}
	}
	return lowering.unionMemberProof(node, source, target, stop)
}

// absentArm is source without its undefined, where the cast is a member cast over a represented union
// with undefined beside it (`node as IsContainer` of a `HasContainerFlags | undefined`), or a downcast of the
// one object beside it (`node as SourceFile` of a `Node | undefined`): the source holds one plain undefined
// and other members, none of them void, null or a phantom undefined, and the target holds no undefined, void
// or null. Two or more other members are the union unionMemberProof proves. One is a plain object a checked
// view reads (plainViewObject), cast to another, and not assignable to it, so the cast claims more than
// presence: a cast that only removes undefined is presentCast's road, which makes one presence check and
// nothing after it. Otherwise nil, and the cast is judged as it was. A target that keeps undefined passes an
// absent value through, which is keepsNullishCast's road.
func (lowering *lowering) absentArm(source, target *checker.Type) *checker.Type {
	if source.Flags()&checker.TypeFlagsUnion == 0 ||
		lowering.includesUndefined(target) ||
		lowering.includesNull(target) {
		return nil
	}
	undefined, others := 0, 0
	for _, member := range source.Types() {
		switch {
		case member.Flags() == checker.TypeFlagsUndefined:
			undefined++
		case member.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsVoid|checker.TypeFlagsNull) != 0 ||
			lowering.phantomUndefined(member):
			return nil
		default:
			others++
		}
	}
	if undefined != 1 || others == 0 {
		return nil
	}
	present := lowering.checker.GetNonNullableType(source)
	if others == 1 {
		if !lowering.plainViewObject(present) ||
			!lowering.plainViewObject(target) ||
			lowering.checker.IsTypeAssignableTo(present, target) {
			return nil
		}
		return present
	}
	if present.Flags()&checker.TypeFlagsUnion == 0 || len(present.Types()) != others {
		return nil
	}
	return present
}

// presentCast is whether a cast in .ts claims presence and nothing else: its source holds plain undefined, plain
// null or both beside its other members, its target is by the checker's identity the source's non-nullable
// type, and castStop would word it as removing them (castDropsNullish), so it is no primitive, array,
// intersection or dictionary the ledger rules apart (`args[0] as Expression` of an `Expression | undefined`, tsc's
// four sites, #b5w3ycg). Such a cast is `args[0]!` spelled as a cast, so it lowers as the check `!` makes
// (nonNullValue). A target keeping either one, a void or a phantom undefined, and any cast in .a, where `!` is
// refused too (checkedAssertionSource), stay as castProof judges them.
func (lowering *lowering) presentCast(node *ast.Node, source, target *checker.Type) bool {
	if !lowering.checkedAssertionSource(node) || source.Flags()&checker.TypeFlagsUnion == 0 {
		return false
	}
	nullish := false
	for _, member := range source.Types() {
		switch {
		case member.Flags() == checker.TypeFlagsUndefined || member.Flags() == checker.TypeFlagsNull:
			nullish = true
		case member.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsVoid|checker.TypeFlagsNull) != 0 ||
			lowering.phantomUndefined(member):
			return false
		}
	}
	return nullish &&
		checker.Checker_isTypeIdenticalTo(lowering.checker, lowering.checker.GetNonNullableType(source), target) &&
		lowering.unionCastCause(source.Types(), target) == castDropsNullish
}

// keepsNullishCast is whether a cast in .ts keeps what its source holds of undefined and null and claims
// something of the rest (`x as L | undefined` of an `N | undefined`, #b5w3ycg), so its meaning composes: a
// nullish value passes through as itself, and a present one is the cast from the present source to the
// present target, which castRoad may already have a road for. Both sides hold only plain undefined or null
// beside other members, as presentCast asks, and the target keeps one. A source with none qualifies
// (binder.ts:2467's `Node as IsBlockScopedContainer | undefined`). Every nullish member the source holds must
// be in the target: an Object holds null and undefined as one null pointer, so a source's null cast to a
// target that keeps only undefined, or the reverse, would print as the target says where Node prints the
// other, and keeps castKeepsNullish's stop. So does a present pair of classes, whose road is castProof's class
// branch, which castRoad doesn't reach, and any cast in .a, where a checked downcast is refused.
func (lowering *lowering) keepsNullishCast(node *ast.Node, source, target *checker.Type) bool {
	if !lowering.checkedAssertionSource(node) {
		return false
	}
	sourceUndefined, sourceNull, sourcePresent, plain := lowering.plainNullish(source)
	if !plain || len(sourcePresent) == 0 {
		return false
	}
	targetUndefined, targetNull, targetPresent, plain := lowering.plainNullish(target)
	if !plain ||
		len(targetPresent) == 0 ||
		!targetUndefined && !targetNull ||
		sourceUndefined && !targetUndefined ||
		sourceNull && !targetNull {
		return false
	}
	for _, member := range append(append([]*checker.Type{}, sourcePresent...), targetPresent...) {
		if !isClassInstance(member) {
			return true
		}
	}
	return false
}

// plainNullish is whether proven holds plain undefined and plain null, and its other members. plain is false
// where a member is void, a phantom undefined, or carries undefined or null beside other flags, which
// keepsNullishCast leaves as castProof judges it.
func (lowering *lowering) plainNullish(
	proven *checker.Type,
) (undefined, null bool, present []*checker.Type, plain bool) {
	for _, member := range castMembers(proven) {
		switch {
		case member.Flags() == checker.TypeFlagsUndefined:
			undefined = true
		case member.Flags() == checker.TypeFlagsNull:
			null = true
		case member.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsVoid|checker.TypeFlagsNull) != 0 ||
			lowering.phantomUndefined(member):
			return false, false, nil, false
		default:
			present = append(present, member)
		}
	}
	return undefined, null, present, true
}

// overlapTarget is a cast from a represented union to one object type that no member is and some member upcasts
// to by Adamic's relation (`node as NamedDeclaration` of a union whose members are each a declaration or not,
// #b5w3ycg 2d). Its claim is a shape, not a tag: by width a value of any member type can hold the target's fields,
// so a tag test would stop a true claim (Language's must on 49e90c66). Adamic ruled it under rulings.md:18, the
// tag check where the tag decides the claim and the checked view everywhere else, so it's a checked view of the
// target with no test at the cast (overlapViewCast).
func (lowering *lowering) overlapTarget(members, targets []*checker.Type) bool {
	if len(targets) != 1 || targets[0].Flags()&checker.TypeFlagsObject == 0 || isClassInstance(targets[0]) {
		return false
	}
	for _, member := range members {
		if lowering.castAssignable(member, targets[0]) && lowering.castAssignable(targets[0], member) {
			return false
		}
	}
	for _, member := range members {
		if lowering.castAssignable(member, targets[0]) {
			return true
		}
	}
	return false
}

// unionMemberProof proves a cast from a represented union to some of its members by a tag every
// member holds as a distinct literal. stop words the branch that finds no proof (castStop). node is the
// cast, whose target's view contract the untagged arm's write judgment reads (untaggedWidening).
func (lowering *lowering) unionMemberProof(
	node *ast.Node,
	source, target *checker.Type,
	stop func(castCause, string) error,
) (castProof, error) {
	members, targets := castMembers(source), castMembers(target)
	if field, objectWrite := lowering.unionMemberWriteGate(source); field != "" {
		if !objectWrite {
			return castProof{}, stop(lowering.unionCastCause(members, target), "")
		}
		return castProof{}, stop(castUnionWrite, field)
	}
	if lowering.overlapTarget(members, targets) {
		return castProof{overlap: true}, nil
	}
	if lowering.untaggedUnionArm(node, source, target, members, targets) {
		return castProof{untagged: true}, nil
	}
	// Checking kind cannot prove a refinement of a member's payload or callback signature.
	for _, wanted := range targets {
		found := false
		for _, member := range members {
			if lowering.castAssignable(member, wanted) && lowering.castAssignable(wanted, member) {
				found = true
			}
		}
		if !found {
			// A refinement is the ledger's payload refinement: narrower than a member of a union its tag tells
			// apart. Narrower than a member of an untagged union is an untagged downcast (unionCastCause).
			if lowering.distinctTagField(members) {
				for _, member := range members {
					if lowering.castAssignable(wanted, member) {
						return castProof{}, stop(castRefinement, "")
					}
				}
			}
			return castProof{}, stop(lowering.unionCastCause(members, target), "")
		}
	}
	// ambiguous is the first field every member holds a literal in that still tells no member apart, which
	// the ledger refuses (a duplicate, an enum alias, mixed representations), where a union with no such
	// field at all wants the checked view nobody has built (castUntaggedUnion).
	ambiguous := ""
	for _, property := range lowering.checker.GetPropertiesOfType(members[0]) {
		proof := castProof{field: property.Name}
		literals := []*checker.Type{}
		valid := true
		for _, member := range members {
			literal := lowering.fieldLiteral(member, proof.field)
			// A one-member enum's member holds any number, so it tells no member apart (tagHoldsAnyNumber).
			if literal == nil || lowering.tagHoldsAnyNumber(literal) {
				valid = false
				if literal == nil {
					literals = nil
				}
				break
			}
			// Enum aliases compare by runtime value, including aliases from different enums.
			for _, previous := range literals {
				if !tagLiteralsDistinct(previous, literal) {
					valid = false
				}
			}
			literals = append(literals, literal)
			if lowering.castAssignable(member, target) {
				proof.allowed = append(proof.allowed, literal)
			}
		}
		if valid && len(proof.allowed) > 0 {
			return proof, nil
		}
		if ambiguous == "" && !valid && literals != nil {
			ambiguous = proof.field
		}
	}
	if ambiguous != "" {
		return castProof{}, stop(castAmbiguousTag, ambiguous)
	}
	return castProof{}, stop(lowering.unionCastCause(members, target), "")
}

// unionMemberWriteGate reports the writable field that would stop the legacy
// proof and whether the stop is the writable-object-union refusal.
func (lowering *lowering) unionMemberWriteGate(source *checker.Type) (field string, objectWrite bool) {
	field = lowering.castUnionWrites(source)
	if field == "" {
		return "", false
	}
	// Primitive and array methods can look like writable slots. Keep their
	// own cast cause, rather than treating them as object-union writes.
	for _, member := range source.Types() {
		if castPrimitiveMember(member) || lowering.castArrayLike(member) {
			return field, false
		}
	}
	return field, true
}

// Writing through a union view must not change a member's tag or narrow payload promise. A common
// mutable slot is safe only if everything the union can write fits every member that owns it. The answer
// is the first field that doesn't, for the refusal to name, or "" when every one does. A name no member
// declares writable (castUnionUnwritten) is no slot.
func (lowering *lowering) castUnionWrites(source *checker.Type) string {
	for _, property := range lowering.checker.GetPropertiesOfType(source) {
		if lowering.checker.IsReadonlySymbol(property) ||
			property.Flags&ast.SymbolFlagsMethod != 0 ||
			lowering.castUnionUnwritten(source, property.Name) {
			continue
		}
		written := lowering.checker.GetTypeOfSymbol(property)
		for _, member := range source.Types() {
			inside := lowering.checker.GetPropertyOfType(member, property.Name)
			if inside == nil || !lowering.castAssignable(written, lowering.checker.GetTypeOfSymbol(inside)) {
				return property.Name
			}
		}
	}
	return ""
}

// castUnionUnwritten is whether every member of source that declares name declares it as a method or a
// readonly field, judged on each member's own symbol. The checker's property for a union is synthetic and
// carries no method flag, so a method every member declares (BuilderProgram | Program's
// getSyntacticDiagnostics) read as a writable field there and refused a cast the rule admits (#b5w3ycg,
// Diagnostics' count). A member that declares the name as a writable field, or whose own symbol is synthetic
// too (an intersection), keeps the slot judged, failing closed. A union holding a primitive or an array keeps
// its methods judged too, so unionMemberProof routes it to its own cause, as it did (castPrimitiveMember,
// castArrayLike): the arm is for object members alone.
func (lowering *lowering) castUnionUnwritten(source *checker.Type, name string) bool {
	for _, member := range source.Types() {
		if castPrimitiveMember(member) || lowering.castArrayLike(member) {
			return false
		}
	}
	found := false
	for _, member := range source.Types() {
		inside := lowering.checker.GetPropertyOfType(member, name)
		if inside == nil {
			continue
		}
		found = true
		if inside.Flags&ast.SymbolFlagsMethod == 0 && !lowering.checker.IsReadonlySymbol(inside) {
			return false
		}
	}
	return found
}

// An erased identity proves no type arguments. Every target parameter must survive directly in
// the source ancestor's arguments, so that nominal invariance already fixes it. A Box<T> whose
// base is a nongeneric Animal is uncheckable; Box<number> and Box<string> have the same tag there.
func (lowering *lowering) classCastArguments(source, target *checker.Type) bool {
	declaration := lowering.classNodeFor(target)
	if declaration == nil || len(declaration.TypeParameters()) == 0 {
		return true
	}
	view := lowering.classView(lowering.checker.GetTypeAtLocation(declaration.Name()), lowering.classNodeFor(source))
	if view == nil {
		return false
	}
	arguments := lowering.checker.GetTypeArguments(view)
	for _, parameter := range declaration.TypeParameters() {
		proven := lowering.checker.GetTypeAtLocation(parameter.Name())
		found := false
		for _, argument := range arguments {
			if argument == proven {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// Ordinary IR exposes the check to both backends and ownership analyses. The operand is one call
// argument; the helper only rereads its parameter, never the source expression.
func (lowering *lowering) checkedClassCast(
	node *ast.Node,
	value ir.Expression,
	targets []*checker.Type,
	message string,
) (ir.Expression, error) {
	identities := []int{}
	for _, target := range targets {
		declaration := lowering.classNodeFor(target)
		if declaration == nil || declaration.Kind != ast.KindClassDeclaration {
			return nil, &Refused{
				Where: lowering.program.Where(node),
				What:  "a cast without a declared class identity",
				Fix:   lowering.castRepair(node),
			}
		}
		if len(declaration.TypeParameters()) > 0 {
			identities = append(identities, lowering.classIdentity(declaration))
		} else {
			instance, instantiateError := lowering.instantiate(declaration, target, node)
			if instantiateError != nil {
				return nil, instantiateError
			}
			identities = append(identities, instance.class)
		}
	}
	function := len(lowering.result.Functions)
	local := len(lowering.result.Locals)
	lowering.result.Locals = append(
		lowering.result.Locals,
		ir.Local{Name: "cast_value", Type: ir.Object, Function: function},
	)
	read := ir.Read{Local: local, Of: ir.Object}
	var condition ir.Expression
	for _, identity := range identities {
		test := ir.InstanceOf{Value: read, Class: identity}
		if condition == nil {
			condition = test
		} else {
			condition = ir.Binary{Operator: ir.Or, Left: condition, Right: test}
		}
	}
	lowering.result.Functions = append(
		lowering.result.Functions,
		ir.Function{Name: "checked_class_cast", Parameters: []int{local}, Returns: ir.Object, Body: []ir.Statement{
			ir.If{Condition: condition, Then: []ir.Statement{ir.Return{Value: read}}},
			ir.Panic{Message: ir.StringConstant{Index: lowering.constant(message)}},
		}},
	)
	return ir.Call{Function: function, Arguments: []ir.Expression{value}, Returns: ir.Object}, nil
}
