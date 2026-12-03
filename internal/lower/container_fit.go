package lower

import (
	"math"
	"slices"
	"strconv"
	"sync/atomic"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
)

// containerFitStop is the stop for a value held one way going where a container is held another. A
// ReadonlyMap or ReadonlySet slot is held as ir.Map (representation), and every operation on it is the
// native map's (object.go's mapMethod and setMethod, MapSize, a for-of's MapEntries), but tsc lets any
// value with the interface's members go there: an object literal, or a class instance, both held as
// ir.Object. On main e4c3a163 such a value lowered, so `m.has('a')` called the JavaScript backend's
// Map.prototype.has on a plain object (exit 70 where Node prints true), natively clang refused the C
// that stored an object pointer in a map slot, and through a field, an element, a union or a callback's
// result the native build ran and crashed (#efx3yb9). Set and Map need [Symbol.toStringTag], a computed
// field that stops already, so only the read-only interfaces carry such a value today. ReadonlyArray
// (its [Symbol.unscopables] and number index) and Promise (its [Symbol.toStringTag]) stop before
// they're reached, so ir.Array and ir.Promise slots aren't judged here; a tuple, held as an object, has
// its own stop where an array goes (tupleWhereArrayGoes).
const containerFitStop = "a Map or Set interface implemented by a value that isn't a Map or Set"

// containerFitWeakStop is containerFitStop for a WeakMap's or a WeakSet's slot.
const containerFitWeakStop = "a WeakMap or WeakSet interface implemented by a value that isn't one"

// pickedArrayFitStop is the stop for a value held other than as an array going where a Pick of an array's
// methods, held as that array, is (pickedArray).
const pickedArrayFitStop = "a Pick of an array's methods implemented by a value that isn't an array"

// containerFitDepth is how many positions deep containerWhereOtherGoes walks any pair of a value and its
// slot unconditionally. Past it a generic pair that can't reach a map fails closed for the converse
// (shape_fit.go): it stops if an array either side can hold could go where a shape the other can hold is,
// so none reaches a structural slot unseen. A generic pair that can reach a map keeps walking until either
// side is a generic growing deeper on the walk's path (typeNesting), where it fails closed, since a value
// nested deeper than the walk can see could carry a shaped value into a map slot unseen (Compiler's depth-5
// probe on #efx3yb9, a class implementing ReadonlyMap five fields down, which crashed natively and printed
// false on JavaScript). A pair of two non-generic types keeps walking too. Past the depth, every pair
// walked counts against containerFitPairCap (#zrnkpdz, #rt5evf5).
const containerFitDepth = 4

// containerFitPairCap bounds how many distinct pairs one walk judges past containerFitDepth. Past the
// bound a pair whose two sides are both non-generic keeps walking (containerFitGeneric), because a
// program has finitely many such types; the cap is what makes that a promise, and a walk that reaches it
// stops under its own reason, failing closed (#zrnkpdz). Correctness's latent census over tsc's 79 roots
// (stage3/census/container-fit, 4,339 logged walks) found at most 79 pairs past the depth in one walk and
// 1,084 judged in all, with no walk reaching the cap, so 4096 leaves room for programs larger than tsc.
const containerFitPairCap = 4096

// containerFitDepthStop is the stop for a generic pair past containerFitDepth whose either side can hold a map
// somewhere and is a generic growing deeper on the walk's path (typeNesting): the walk fails closed there,
// since it can't follow the pair to its end, though no map need be in the way. It was containerFitStop's
// words, so the meter filed these under a family they aren't in: on tsc's Nov 17 meter all 35 sites were
// this gate, none a value going where a map is held (Correctness's scout on #rt5evf5, 007759fd).
var containerFitDepthStop = "a generic comparison deeper than " +
	strconv.Itoa(containerFitDepth) +
	" positions that can reach a Map"

// containerFitCapStop is the stop for a walk that reached containerFitPairCap.
var containerFitCapStop = "a fit walk past " + strconv.Itoa(containerFitPairCap) + " distinct pairs"

// containerMentionDepth bounds mentionsHeld. Reaching it counts as a mention, so it fails closed too.
const containerMentionDepth = 16

// containerHeld is what either direction carries: a map or a weak collection, and for the converse an
// array too.
var containerHeld = []ir.Type{ir.Map, ir.Array, ir.WeakCollection}

// containerFitNoLean is a leans that leans on nothing.
const containerFitNoLean = math.MaxInt

// containerWhereOtherGoes is the stop for a value of type value, going where target is expected, that
// carries a value held one way to where a container is held another, or "" if it carries none, in either
// direction: a value held other than as a map where a map is held (#efx3yb9), or a real Map, Set or array
// where a structural object type is held, read by a member shapeFitServed doesn't serve (#nw6d7ws,
// shape_fit.go). It looks directly, as an array's elements, as a Map's keys or values, as a field of an
// object or an intersection or a value of a dictionary, or as a function's result, or the other way round
// for a function's parameters. It's keyed on representation alone, so it asks nothing of the syntax that
// made the value (Adamic's rulings on #efx3yb9 and #nw6d7ws). A value of any, never or a type
// representation can't read is some other check's to stop, and isn't judged here. When neither side can
// hold a map or an array anywhere (mentionsHeld), no position can carry one, and the pair isn't walked at
// all: that's what keeps a Promise's then, which makes a new instantiation at every step, out of the walk.
// libraryArgument says the value is a library call's own argument (libraryCallArgument), which only the
// converse's top position reads (shapeFitProtocols).
func (lowering *lowering) containerWhereOtherGoes(
	value *checker.Type,
	target *checker.Type,
	libraryArgument bool,
) string {
	if !lowering.mentionsHeld(value, containerHeld, 0, map[*checker.Type]bool{}) &&
		!lowering.mentionsHeld(target, containerHeld, 0, map[*checker.Type]bool{}) {
		return ""
	}
	if lowering.containerFits == nil {
		lowering.containerFits = map[containerFitPair]string{}
	}
	walk := &containerFitWalk{
		busy:  map[containerFitPair]int{},
		done:  map[containerFitPair]containerFitAnswer{},
		frame: containerFitAnswer{leans: containerFitNoLean},
	}
	return lowering.containerPairGoes(value, target, libraryArgument, 0, walk)
}

// containerFitPair is a value's type and the type it goes where, the walk's unit and the memo's key.
type containerFitPair [2]*checker.Type

// containerFitAnswer is what judging one pair found: its stop or "", whether the answer passed through
// the depth gate or the cap (tainted, so it holds only at the depth it was walked at), and the lowest
// stack index of a pair still in progress that it assumed fits (leans), or containerFitNoLean.
type containerFitAnswer struct {
	stop    string
	tainted bool
	leans   int
}

// containerFitWalk is one containerWhereOtherGoes walk's state. busy is each pair in progress by its
// stack index; done is each pair judged in this walk; frame is the running pair's taint and leans,
// gathered from what it reached; held is each done fit still leaning on a pair in progress, waiting for
// that pair to finish; pastDepth counts the pairs judged past containerFitDepth; values and targets
// count, for each side, the generics growing deeper on the path of pairs in progress.
type containerFitWalk struct {
	busy      map[containerFitPair]int
	done      map[containerFitPair]containerFitAnswer
	frame     containerFitAnswer
	held      []containerFitPair
	pastDepth int
	values    typeNesting
	targets   typeNesting
}

// containerFitPairsJudged, when a test sets it, counts the pairs containerPairJudged judges, so a pin
// can bound a walk by its work rather than by a clock (#rt5evf5).
var containerFitPairsJudged atomic.Pointer[atomic.Int64]

// absorb gathers what a reached pair's answer rests on into the running pair's.
func (walk *containerFitWalk) absorb(answer containerFitAnswer) {
	walk.frame.tainted = walk.frame.tainted || answer.tainted
	walk.frame.leans = min(walk.frame.leans, answer.leans)
}

// mentionsHeld reports whether a value of type proven can hold a value held as one of held anywhere
// inside (eachReached), and past containerMentionDepth it answers yes.
func (lowering *lowering) mentionsHeld(
	proven *checker.Type,
	held []ir.Type,
	depth int,
	seen map[*checker.Type]bool,
) bool {
	return lowering.eachReached(proven, depth, seen, func(reached *checker.Type) bool {
		of, known := lowering.representation(reached)
		return known && slices.Contains(held, of)
	})
}

// eachReached calls visit with every type a value of type proven can hold, until visit answers true:
// itself, a type argument, a field, a dictionary's values, or a parameter or result of its call and
// construct signatures, read from their declarations so a generic method's own type parameters stay the
// same types at every step. A library interface or class holds only what its type arguments say (a
// Promise<number> holds no map), but an anonymous type the library declares, such as Map.forEach's
// callback instantiated for a Map<string, Map<string, number>>, holds what its signatures and fields
// do, since it has no type arguments to say it. A type parameter holds what its constraint does. Each type is read
// once. It answers true when visit does, and past containerMentionDepth too, so a caller reading true as a mention
// fails closed.
//
// Mutates: seen is the walk's visited types, shared by every step of one walk so each type is read once.
func (lowering *lowering) eachReached(
	proven *checker.Type,
	depth int,
	seen map[*checker.Type]bool,
	visit func(*checker.Type) bool,
) bool {
	if proven == nil || seen[proven] {
		return false
	}
	if depth > containerMentionDepth {
		return true
	}
	seen[proven] = true
	if visit(proven) {
		return true
	}
	flags := proven.Flags()
	if flags&checker.TypeFlagsUnionOrIntersection != 0 {
		for _, member := range proven.Types() {
			if lowering.eachReached(member, depth+1, seen, visit) {
				return true
			}
		}
		return false
	}
	if flags&checker.TypeFlagsTypeParameter != 0 {
		return lowering.eachReached(lowering.checker.GetBaseConstraintOfType(proven), depth+1, seen, visit)
	}
	if flags&checker.TypeFlagsObject == 0 {
		return false
	}
	for _, argument := range lowering.typeArguments(proven) {
		if lowering.eachReached(argument, depth+1, seen, visit) {
			return true
		}
	}
	if lowering.librarySymbol(proven.Symbol()) && proven.ObjectFlags()&checker.ObjectFlagsAnonymous == 0 {
		return false
	}
	for _, field := range lowering.checker.GetPropertiesOfType(proven) {
		if lowering.eachReached(lowering.checker.GetTypeOfSymbol(field), depth+1, seen, visit) {
			return true
		}
	}
	for _, info := range lowering.checker.GetIndexInfosOfType(proven) {
		if lowering.eachReached(info.ValueType(), depth+1, seen, visit) {
			return true
		}
	}
	for _, kind := range []checker.SignatureKind{checker.SignatureKindCall, checker.SignatureKindConstruct} {
		for _, signature := range lowering.checker.GetSignaturesOfType(proven, kind) {
			if declaration := signature.Declaration(); declaration != nil && ast.IsFunctionLike(declaration) {
				signature = lowering.checker.GetSignatureFromDeclaration(declaration)
			}
			for _, parameter := range signature.Parameters() {
				if lowering.eachReached(lowering.checker.GetTypeOfSymbol(parameter), depth+1, seen, visit) {
					return true
				}
			}
			if lowering.eachReached(lowering.checker.GetReturnTypeOfSignature(signature), depth+1, seen, visit) {
				return true
			}
		}
	}
	return false
}

// containerPairGoes is containerWhereOtherGoes' walk of one pair, depth positions in. libraryArgument
// holds only at the top and through a union's members there.
//
// Three bounds end a walk, each counting one thing (Adamic's ruling on #rt5evf5):
//   - repetition: a pair met again while it's in progress (walk.busy, the first check below) answers at
//     once, so a self-referential pair that repeats without growing, Node through its parent or a Box<T>
//     holding a Box<T>, ends there rather than at the cap;
//   - growth: a generic that grows deeper on the walk's path (walk.values and walk.targets, typeNesting)
//     is refused past containerFitDepth, where the walk fails closed, since each step is a new pair the
//     visited set never repeats;
//   - breadth: containerFitPairCap counts the pairs judged past containerFitDepth in one walk, and fails
//     closed past it.
//
// A pair's fit is a fact about its two types, so one judged whole is kept program-wide (l.containerFits)
// and every later walk that meets it reads that answer. Kept means judged without the depth gate or the
// cap, whose answers hold only at the depth they were met, and leaning on no pair still in progress: a
// pair met again while it's being judged is assumed to fit, so its own cycle can be walked, and a fit
// that leaned on it is held until it finishes. If it finishes clean, what leaned on it is kept; if it
// stops, every fit held inside it is forgotten, since any of them may have assumed a fit that wasn't,
// and judged again if it's met again (a fit can lean on two pairs in progress, and a union may swallow
// the inner one's stop, so forgetting by the lowest lean alone would keep a stale yes). A stop
// is kept at once: assuming fits only hides stops, so a stop found under that assumption is a stop
// without it. A pair met again after it was judged answers what it was judged, never "" for a stop.
//
// Mutates: walk is the walk's state, which every pair of one containerWhereOtherGoes walk reads and adds to.
func (lowering *lowering) containerPairGoes(
	value *checker.Type,
	target *checker.Type,
	libraryArgument bool,
	depth int,
	walk *containerFitWalk,
) string {
	if value == nil || target == nil || value == target {
		return ""
	}
	pair := containerFitPair{value, target}
	if index, busy := walk.busy[pair]; busy {
		walk.frame.leans = min(walk.frame.leans, index)
		return ""
	}
	if answer, done := walk.done[pair]; done {
		walk.absorb(answer)
		return answer.stop
	}
	if stop, kept := lowering.containerFits[pair]; kept && !libraryArgument {
		return stop
	}
	index, heldFrom := len(walk.busy), len(walk.held)
	walk.busy[pair] = index
	outer := walk.frame
	walk.frame = containerFitAnswer{leans: containerFitNoLean}
	stop := lowering.containerPairJudged(value, target, libraryArgument, depth, walk)
	answer := walk.frame
	answer.stop = stop
	delete(walk.busy, pair)
	if libraryArgument {
		// Only the top's converse reads libraryArgument (shapeFitProtocols), so this answer isn't a
		// fact about the pair alone.
		answer.tainted = true
	}
	if stop != "" || answer.leans >= index {
		answer.leans = containerFitNoLean
	}
	walk.settle(lowering, index, heldFrom, answer)
	walk.done[pair] = answer
	switch {
	case answer.tainted:
	case answer.leans < index:
		walk.held = append(walk.held, pair)
	default:
		lowering.containerFits[pair] = stop
	}
	walk.frame = outer
	walk.absorb(answer)
	return stop
}

// settle decides, as the pair at stack index finishes with answer, every fit held since it started
// (walk.held[heldFrom:]), all of which were judged inside it. If it stops, each is forgotten, since any
// of them may have assumed it fits; if its answer is tainted, so is each. Otherwise each that leaned on
// it now leans on what it leaned on, and is kept once that's nothing.
func (walk *containerFitWalk) settle(lowering *lowering, index int, heldFrom int, answer containerFitAnswer) {
	held := walk.held[:heldFrom]
	for _, pair := range walk.held[heldFrom:] {
		fit := walk.done[pair]
		switch {
		case answer.stop != "":
			delete(walk.done, pair)
			continue
		case answer.tainted:
			fit.tainted, fit.leans = true, containerFitNoLean
		case fit.leans >= index:
			fit.leans = answer.leans
		default:
			fit.leans = min(fit.leans, answer.leans)
		}
		walk.done[pair] = fit
		if fit.tainted {
			continue
		}
		if fit.leans == containerFitNoLean {
			lowering.containerFits[pair] = fit.stop
			continue
		}
		held = append(held, pair)
	}
	walk.held = held
}

// containerFitGeneric reports whether a type can name a new type at every step of a walk: one with type
// arguments, a type parameter or anything else instantiable, an instantiated anonymous or mapped type, or
// a union or intersection with such a member. Past containerFitDepth only a pair with a side like this
// meets the depth gate, so a Promise's then, which makes a new instantiation at every step, still ends.
func (lowering *lowering) containerFitGeneric(proven *checker.Type) bool {
	flags := proven.Flags()
	if flags&checker.TypeFlagsUnionOrIntersection != 0 {
		return slices.ContainsFunc(proven.Types(), lowering.containerFitGeneric)
	}
	if flags&checker.TypeFlagsInstantiable != 0 {
		return true
	}
	if flags&checker.TypeFlagsObject == 0 {
		return false
	}
	return len(lowering.typeArguments(proven)) > 0 ||
		proven.ObjectFlags()&(checker.ObjectFlagsInstantiated|checker.ObjectFlagsMapped) != 0
}

// containerFitInstanceBound reports whether a type is, or has as a union or intersection member, a type
// parameter or anything else instantiable, whose representation depends on the instance being lowered.
func (lowering *lowering) containerFitInstanceBound(proven *checker.Type) bool {
	if proven.Flags()&checker.TypeFlagsUnionOrIntersection != 0 {
		return slices.ContainsFunc(proven.Types(), lowering.containerFitInstanceBound)
	}
	return proven.Flags()&checker.TypeFlagsInstantiable != 0
}

// containerPairJudged is containerPairGoes' judgment of a pair it hasn't met.
//
// Mutates: walk is the walk's state, whose running pair's taint and count past the depth this judgment adds to.
func (lowering *lowering) containerPairJudged(
	value *checker.Type,
	target *checker.Type,
	libraryArgument bool,
	depth int,
	walk *containerFitWalk,
) string {
	if counter := containerFitPairsJudged.Load(); counter != nil {
		counter.Add(1)
	}
	// Every pair is open on the path while it's judged, so a generic growing deeper is seen whichever
	// position it grows through. A refusal only matters past the depth, where it ends a walk that could
	// otherwise go on forever; before it, the depth itself bounds the path.
	valueOpen, leaveValue := walk.values.enter(value)
	defer leaveValue()
	targetOpen, leaveTarget := walk.targets.enter(target)
	defer leaveTarget()
	if lowering.containerFitInstanceBound(value) || lowering.containerFitInstanceBound(target) {
		// A type parameter is what the instance being lowered made it (representation reads
		// l.substitution), so an answer that judged one holds only in this instance.
		walk.frame.tainted = true
	}
	if value.Flags()&checker.TypeFlagsUnion != 0 {
		// Any member that may be there.
		for _, member := range value.Types() {
			if stop := lowering.containerPairGoes(member, target, libraryArgument, depth+1, walk); stop != "" {
				return stop
			}
		}
		return ""
	}
	if target.Flags()&checker.TypeFlagsUnion != 0 {
		// Into a union: fine if a member that takes the value takes it as it is. A member it isn't
		// assignable to (undefined, for an object) never holds it.
		stop := ""
		for _, member := range target.Types() {
			if !lowering.checker.IsTypeAssignableTo(value, member) {
				continue
			}
			if stop = lowering.containerPairGoes(value, member, libraryArgument, depth+1, walk); stop == "" {
				return ""
			}
		}
		return stop
	}
	if value.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsNever) != 0 {
		return ""
	}
	judgedTarget := target
	if picked := lowering.pickedArray(target); picked != nil {
		// A Pick of an array's methods is held as the array (pickedArray), but tsc lets any value with those
		// methods go there: an object literal with a push, or a class instance with one, both held as
		// ir.Object, which natively clang refused where an array goes (J-jjmfxnc). Only an array goes, and its
		// elements go where the Pick's array's do (#kr1v0tn A, Lower's first condition).
		if held, known := lowering.representation(value); !known || held != ir.Array {
			return pickedArrayFitStop
		}
		judgedTarget = picked
	}
	if slot, known := lowering.representation(judgedTarget); known && slot == ir.Map {
		held, known := lowering.representation(value)
		if known && held != ir.Map {
			return containerFitStop
		}
		if !known {
			// An intersection Adamic holds no way at all (Fake & { tag: 1 }, a class or a collection
			// inside) can't be proven a map, so it fails closed. Any other unread type is some other
			// check's to stop.
			if value.Flags()&checker.TypeFlagsIntersection != 0 {
				return containerFitStop
			}
			return ""
		}
		if !lowering.isLibraryType(value, "Map", "ReadonlyMap", "Set", "ReadonlySet") {
			return ""
		}
		// A map's keys and values go where the slot's go.
		return lowering.pairwiseContainerPairGoes(
			lowering.typeArguments(value),
			lowering.typeArguments(judgedTarget),
			depth,
			walk,
		)
	}
	if slot, known := lowering.representation(judgedTarget); known && slot == ir.WeakCollection {
		// A WeakMap's or WeakSet's slot takes only a real one: anything else tsc lets through (an object
		// implementing the interface, which needs [Symbol.toStringTag], a computed field that stops already)
		// would reach the runtime's weak table as an object. Its keys and values are invariance's.
		if held, known := lowering.representation(value); !known || held != ir.WeakCollection {
			return containerFitWeakStop
		}
		return ""
	}
	if stop, judged := lowering.shapeFit(value, judgedTarget, libraryArgument); judged {
		// The converse: a map or an array where a structural object type is held, a leaf that costs
		// nothing at any depth, like the map slot above.
		return stop
	}
	// checker.ts:21784's inline generator meets two ir.Object IteratorYieldResults past
	// the depth gate only because the iterator wrapper adds levels. Unwrap the bundled
	// lib's yield arm by declaration symbol, using the remaining depth (not a fresh
	// walk) and the same memo, cycle and cap state. The reproducer needs only this
	// yield arm: IteratorReturnResult and every other protocol pair keep their ordinary
	// walk; raising the depth for all protocol types would be a broader claim.
	if containerYieldResultPair(value, judgedTarget) {
		return lowering.pairwiseContainerPairGoes(
			lowering.typeArguments(value),
			lowering.typeArguments(judgedTarget),
			depth,
			walk,
		)
	}
	if depth > containerFitDepth {
		if lowering.containerFitGeneric(value) || lowering.containerFitGeneric(judgedTarget) {
			if !lowering.mentionsHeld(value, []ir.Type{ir.Map}, 0, map[*checker.Type]bool{}) &&
				!lowering.mentionsHeld(judgedTarget, []ir.Type{ir.Map}, 0, map[*checker.Type]bool{}) {
				// A generic pair this deep that can't reach a map stops only if an array either side can
				// hold could go where a shape the other side can hold is (shape_fit.go). Its answer holds
				// only this deep.
				walk.frame.tainted = true
				if stop := lowering.shapeFitReached(value, judgedTarget); stop != "" {
					return stop
				}
				return lowering.shapeFitReached(judgedTarget, value)
			}
			if !valueOpen || !targetOpen {
				// A side is a generic growing deeper on this path, which could go on forever, so the walk
				// fails closed here. Its answer holds only on this path.
				walk.frame.tainted = true
				return containerFitDepthStop
			}
			// Otherwise the pair keeps walking: tsc's 35 sites at this gate were predicates, NodeArrays
			// and nodes whose walk reaches a Map only through Node's own fields (#rt5evf5).
		}
		// Two non-generic sides keep walking, as a node narrowed from tsc's Node does through its parent
		// chain to Node's own fields (#zrnkpdz), until the cap.
		walk.pastDepth++
		if walk.pastDepth > containerFitPairCap {
			walk.frame.tainted = true
			return containerFitCapStop
		}
	}
	if (lowering.isArrayType(value) || checker.IsTupleType(value)) &&
		(lowering.isArrayType(judgedTarget) || checker.IsTupleType(judgedTarget)) {
		values, targets := lowering.typeArguments(value), lowering.typeArguments(judgedTarget)
		if lowering.isArrayType(judgedTarget) && len(targets) == 1 {
			// Every element of a tuple goes where the array's element goes.
			for _, element := range values {
				if stop := lowering.containerPairGoes(element, targets[0], false, depth+1, walk); stop != "" {
					return stop
				}
			}
			return ""
		}
		return lowering.pairwiseContainerPairGoes(values, targets, depth, walk)
	}
	if value.Flags()&(checker.TypeFlagsObject|checker.TypeFlagsIntersection) == 0 ||
		judgedTarget.Flags()&(checker.TypeFlagsObject|checker.TypeFlagsIntersection) == 0 {
		// An intersection carries no TypeFlagsObject, but its fields and signatures read as an object's
		// do, so it's walked the same way: { m: ReadonlyMap } & { tag: 1 } fed { m: shaped, tag: 1 }, or
		// { m: Fake } & { tag: 1 } seen as { readonly m: ReadonlyMap }, both lowered and crashed natively
		// on b4478772 (#efx3yb9, Compiler's must). containerWhereOtherGoes walks only when a side can
		// hold a map or an array, so this costs nothing elsewhere.
		return ""
	}
	if value.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
		judgedTarget.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
		value.Target() != nil &&
		value.Target() == judgedTarget.Target() {
		// Two instantiations of one generic (Promise<Map> as Promise<ReadonlyMap>, Box<A> as Box<B>) hold
		// what their type arguments say, and an argument may flow either way (a parameter of T), so each
		// pair is judged both ways rather than walking members whose generic methods never end.
		values, targets := lowering.typeArguments(value), lowering.typeArguments(judgedTarget)
		if stop := lowering.pairwiseContainerPairGoes(values, targets, depth, walk); stop != "" {
			return stop
		}
		return lowering.pairwiseContainerPairGoes(targets, values, depth, walk)
	}
	valueSignatures := lowering.checker.GetSignaturesOfType(value, checker.SignatureKindCall)
	targetSignatures := lowering.checker.GetSignaturesOfType(judgedTarget, checker.SignatureKindCall)
	if len(valueSignatures) == 1 && len(targetSignatures) == 1 {
		// A function: what it returns goes where the target's result goes, and what the target is
		// called with goes to its parameters.
		if stop := lowering.containerPairGoes(
			lowering.checker.GetReturnTypeOfSignature(valueSignatures[0]),
			lowering.checker.GetReturnTypeOfSignature(targetSignatures[0]),
			false,
			depth+1,
			walk,
		); stop != "" {
			return stop
		}
		valueParameters, targetParameters := valueSignatures[0].Parameters(), targetSignatures[0].Parameters()
		if lowering.censusNeverRestSignature(targetSignatures[0]) {
			targetParameters = nil
		}
		for index := range valueParameters {
			if index < len(targetParameters) {
				if stop := lowering.containerPairGoes(
					lowering.checker.GetTypeOfSymbol(targetParameters[index]),
					lowering.checker.GetTypeOfSymbol(valueParameters[index]),
					false,
					depth+1,
					walk,
				); stop != "" {
					return stop
				}
			}
		}
		return ""
	}
	for _, field := range lowering.checker.GetPropertiesOfType(judgedTarget) {
		if inside := lowering.checker.GetPropertyOfType(value, field.Name); inside != nil {
			if stop := lowering.containerPairGoes(
				lowering.checker.GetTypeOfSymbol(inside),
				lowering.checker.GetTypeOfSymbol(field),
				false,
				depth+1,
				walk,
			); stop != "" {
				return stop
			}
		}
	}
	for _, info := range lowering.checker.GetIndexInfosOfType(judgedTarget) {
		// A dictionary's values: the value's own dictionary values, and each field it has.
		for _, own := range lowering.checker.GetIndexInfosOfType(value) {
			if own.KeyType() == info.KeyType() {
				if stop := lowering.containerPairGoes(
					own.ValueType(),
					info.ValueType(),
					false,
					depth+1,
					walk,
				); stop != "" {
					return stop
				}
			}
		}
		for _, field := range lowering.checker.GetPropertiesOfType(value) {
			if field.Flags&ast.SymbolFlagsMethod == 0 {
				if stop := lowering.containerPairGoes(
					lowering.checker.GetTypeOfSymbol(field),
					info.ValueType(),
					false,
					depth+1,
					walk,
				); stop != "" {
					return stop
				}
			}
		}
	}
	return ""
}

func (lowering *lowering) pairwiseContainerPairGoes(
	values []*checker.Type,
	targets []*checker.Type,
	depth int,
	walk *containerFitWalk,
) string {
	for index := range values {
		if index < len(targets) {
			if stop := lowering.containerPairGoes(values[index], targets[index], false, depth+1, walk); stop != "" {
				return stop
			}
		}
	}
	return ""
}

// containerYieldResultPair identifies references to the same bundled lib declaration,
// never a program's own interface with the same name.
func containerYieldResultPair(value, target *checker.Type) bool {
	if value.Flags()&checker.TypeFlagsObject == 0 ||
		target.Flags()&checker.TypeFlagsObject == 0 ||
		value.ObjectFlags()&checker.ObjectFlagsReference == 0 ||
		target.ObjectFlags()&checker.ObjectFlagsReference == 0 ||
		value.Target() == nil ||
		target.Target() == nil {
		return false
	}
	symbol := value.Target().Symbol()
	return symbol != nil &&
		symbol == target.Target().Symbol() &&
		symbol.Name == "IteratorYieldResult" &&
		len(symbol.Declarations) != 0 &&
		load.IsLibrary(ast.GetSourceFileOfNode(symbol.Declarations[0]))
}
