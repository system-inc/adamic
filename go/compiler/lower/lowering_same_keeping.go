package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// sameKeeping reports whether a value of type from, seen as type to, keeps everything inside it the
// same way through both: every field to has, every element, map key and value, and every parameter
// and result of a function, Weak in both or in neither, all the way down. And no rest is hidden from
// the next view anywhere inside it (restHiddenWithin).
func (lowering *lowering) sameKeeping(from *checker.Type, to *checker.Type, visited map[[2]*checker.Type]bool) bool {
	return lowering.sameKeepingWalk(from, to, visited) &&
		!lowering.restHiddenWithin(from, to, false, map[restHiddenPair]bool{})
}

// sameKeepingWalk is sameKeeping's walk of what each side keeps weakly or strongly, and of each
// function's slots by representation.
func (lowering *lowering) sameKeepingWalk(
	from *checker.Type,
	to *checker.Type,
	visited map[[2]*checker.Type]bool,
) bool {
	return lowering.sameKeepingWalkMode(from, to, visited, false, nil, false, false)
}

// Mutates: visited is the walk's set of pairs met, shared with every call the walk makes, so a lap back to a pair
// answers same.
func (lowering *lowering) sameKeepingWalkMode(
	from, to *checker.Type,
	visited map[[2]*checker.Type]bool,
	weakOnly bool,
	nesting *keepingNesting,
	insideSlot, singleCallable bool,
) bool {
	if from == to {
		return true
	}
	// A union holding a Buffer as itself is judged whole, before the union block below splits it into
	// members the storage walk doesn't judge as Buffers: { readonly x: string | Buffer } seen as
	// { readonly x: unknown } handed the Buffer out as an unknown, whose String panics natively where
	// Node decodes it. valueSlotKeeps judges the same pair at the top (nodeBufferUnionSeenAs).
	if lowering.nodeBufferUnionSeenAs(from, to) {
		lowering.keptBufferUnionView = true
		return false
	}
	members := func(subjectType *checker.Type) ([]*checker.Type, int) {
		parts := []*checker.Type{subjectType}
		if subjectType.Flags()&checker.TypeFlagsUnion != 0 {
			parts = subjectType.Types()
		}
		present := 0
		for _, part := range parts {
			if part.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsNull) == 0 {
				present++
			}
		}
		return parts, present
	}
	fromMembers, fromCount := members(from)
	toMembers, toCount := members(to)
	// Compare unions before present erases them, including unions reached through slots.
	// Callable slot comparisons apply to the one-callable-member case below.
	if fromCount > 1 || toCount > 1 {
		if toCount <= 1 && lowering.present(to) == nil {
			// An unreadable side answers same until #77r8j7m: the flat inversion stopped brands, generics and never
			// (measured Nov 16).
			return true
		}
		// A value written into a Weak slot may create a Weak. Below that value's
		// boundary, a view must preserve each stored member's own keeping.
		if insideSlot {
			weakMembers := func(members []*checker.Type) (map[*checker.Type]bool, map[*checker.Type]bool) {
				weak, strong := map[*checker.Type]bool{}, map[*checker.Type]bool{}
				for _, member := range members {
					if target := lowering.weakTarget(member); target != nil {
						weak[target] = true
					} else {
						strong[member] = true
					}
				}
				return weak, strong
			}
			fromWeak, fromStrong := weakMembers(fromMembers)
			toWeak, toStrong := weakMembers(toMembers)
			for target := range fromWeak {
				if !toWeak[target] || toStrong[target] {
					return false
				}
			}
			for target := range toWeak {
				if !fromWeak[target] || fromStrong[target] {
					return false
				}
			}
		}
		// Visited is fresh per ordinary union block; nesting is shared across modes so the bound holds through callable
		// fields.
		unionVisited, unionNesting := visited, nesting
		if !weakOnly {
			unionVisited = map[[2]*checker.Type]bool{}
			if unionNesting == nil {
				unionNesting = &keepingNesting{}
			}
		}
		pair := [2]*checker.Type{from, to}
		// Coinductive same: any false on the cycle fails the whole walk; see TestUnionKeepingRepeatingLapFinishes.
		if unionVisited[pair] {
			return true
		}
		unionVisited[pair] = true
		callableCount := func(members []*checker.Type) int {
			count := 0
			for _, member := range members {
				if member.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsNull) == 0 &&
					lowering.keepingCallable(member) {
					count++
				}
			}
			return count
		}
		singleCallable := callableCount(fromMembers) == 1 && callableCount(toMembers) == 1
		for _, member := range fromMembers {
			for _, target := range toMembers {
				const nullish = checker.TypeFlagsUndefined | checker.TypeFlagsNull
				// Nullish members store nothing, and the union tag says which member is live.
				if (member.Flags()&nullish != 0) != (target.Flags()&nullish != 0) {
					continue
				}
				if !lowering.sameKeepingWalkMode(
					member,
					target,
					unionVisited,
					true,
					unionNesting,
					insideSlot,
					singleCallable,
				) {
					return false
				}
			}
		}
		return true
	}
	presentFrom, presentTo := lowering.present(from), lowering.present(to)
	// An unreadable side answers same until #77r8j7m: the flat inversion stopped brands, generics and never (measured
	// Nov 16). Coinductive same: any false on the cycle fails the whole walk; see TestUnionKeepingRepeatingLapFinishes.
	if presentFrom == nil ||
		presentTo == nil ||
		presentFrom == presentTo ||
		visited[[2]*checker.Type{presentFrom, presentTo}] {
		return true
	}
	visited[[2]*checker.Type{presentFrom, presentTo}] = true
	if weakOnly {
		return lowering.sameKeepingStorage(presentFrom, presentTo, visited, nesting, singleCallable)
	}
	if fromKind, toKind := lowering.typedArrayKind(
		presentFrom,
	), lowering.typedArrayKind(presentTo); fromKind != 0 || toKind != 0 {
		return fromKind != 0 && fromKind == toKind
	}
	if !lowering.nodeBufferView(presentFrom, presentTo) {
		return false
	}
	if fromElement, toElement := lowering.recordElement(presentFrom), lowering.recordElement(
		presentTo,
	); fromElement != nil && toElement != nil {
		return lowering.sameKeepingWalkMode(fromElement, toElement, visited, false, nesting, true, false)
	}
	same := func(inside, viewed *checker.Type) bool {
		fromKept, _ := lowering.kept(inside)
		toKept, _ := lowering.kept(viewed)
		return (fromKept == ir.Weak) == (toKept == ir.Weak) &&
			lowering.sameKeepingWalkMode(inside, viewed, visited, false, nesting, true, false)
	}
	// Checked before the switch, so the property loop below still runs for these pairs.
	if !lowering.sameLibraryTargetArguments(presentFrom, presentTo, same) {
		return false
	}
	fromSignatures := lowering.checker.GetSignaturesOfType(presentFrom, checker.SignatureKindCall)
	toSignatures := lowering.checker.GetSignaturesOfType(presentTo, checker.SignatureKindCall)
	switch {
	case len(fromSignatures) > 0 && len(toSignatures) > 0:
		sameCallable := func(inside, viewed *checker.Type) bool {
			return lowering.callableKeeping(inside, viewed, toSignatures[0], visited, nesting)
		}
		fromParameters, toParameters := fromSignatures[0].Parameters(), toSignatures[0].Parameters()
		if lowering.censusNeverRestSignature(toSignatures[0]) {
			toParameters = nil
		}
		for index := 0; index < len(fromParameters) && index < len(toParameters); index++ {
			if !sameCallable(
				lowering.checker.GetTypeOfSymbol(fromParameters[index]),
				lowering.checker.GetTypeOfSymbol(toParameters[index]),
			) {
				return false
			}
		}
		// A rest parameter collects every argument at and past its position into its array, each copied
		// from the caller's own slot with no conversion to the element's representation (ClosureArgumentLayout,
		// copyRest). So the rest's element is judged against each view parameter it collects, and against
		// a view rest's element, as a fixed parameter is: (...items: (string | number)[]) seen as
		// (a: string, b: number) packed b's raw double where a boxed union goes, and clang refused the C
		// (#2t3h708). Converting each element at the call is #8q1pjsp.
		if _, _, _, differs := lowering.restCollectedOtherwise(
			fromSignatures[0],
			toSignatures[0],
			sameCallable,
		); differs {
			return false
		}
		return sameCallable(
			lowering.checker.GetReturnTypeOfSignature(fromSignatures[0]),
			lowering.checker.GetReturnTypeOfSignature(toSignatures[0]),
		)
	case presentFrom.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
		presentTo.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
		(lowering.isArrayType(presentFrom) ||
			checker.IsTupleType(presentFrom) ||
			lowering.isLibraryType(presentFrom, "Map", "ReadonlyMap", "Set", "ReadonlySet")):
		fromArguments, toArguments := lowering.typeArguments(presentFrom), lowering.typeArguments(presentTo)
		for index := 0; index < len(fromArguments) && index < len(toArguments); index++ {
			if !same(fromArguments[index], toArguments[index]) {
				return false
			}
		}
	default:
		for _, viewed := range lowering.checker.GetPropertiesOfType(presentTo) {
			if viewed.Flags()&ast.SymbolFlagsMethod != 0 {
				if inside := lowering.checker.GetPropertyOfType(presentFrom, viewed.Name()); inside != nil &&
					!lowering.sameWeakMethodSlots(
						lowering.checker.GetTypeOfSymbol(inside),
						lowering.checker.GetTypeOfSymbol(viewed),
					) {
					return false
				}
				continue
			}
			if inside := lowering.checker.GetPropertyOfType(
				presentFrom,
				viewed.Name(),
			); inside != nil &&
				!same(lowering.checker.GetTypeOfSymbol(inside), lowering.checker.GetTypeOfSymbol(viewed)) {
				return false
			}
		}
	}
	return true
}

// sameKeepingStorage compares stored slots, including source methods facing view properties; only view methods stay
// skipped.
// Mutates: nesting is the walk's bound, shared with every call the walk makes, whose open pairs this marks going in
// and deletes coming out.
func (lowering *lowering) sameKeepingStorage(
	from, to *checker.Type,
	visited map[[2]*checker.Type]bool,
	nesting *keepingNesting,
	singleCallable bool,
) bool {
	// A pair already open on this path answers same for now: the walk is a conjunction, so any
	// difference on the cycle fails the whole walk, and this provisional same is never the answer
	// reported (TestUnionKeepingRepeatingLapFinishes). Without it, a repeating lap's types never grow, so the nesting
	// bound never stops it.
	pair := keepingPair{from: from, to: to, singleCallable: singleCallable}
	if nesting.open[pair] {
		return true
	}
	if nesting.open == nil {
		nesting.open = map[keepingPair]bool{}
	}
	nesting.open[pair] = true
	defer delete(nesting.open, pair)
	// Typed arrays and Buffers aren't judged here: under all pairs a typed array meets every other
	// member as a non-twin (Uint8Array beside Box, or beside Uint16Array), so a kind check stops
	// legitimate writes (TestNarrowedUnionTypedArrayTag's write, measured Nov 16). Their twin rule is
	// its own task (#r496zrk, row 14); ordinary mode keeps its top-level checks.
	// Closure slots have no type descriptor, so callable twins must agree on parameter and result representation
	// (#svbn0aj, a1).
	sameCallablePair := func(inside, viewed *checker.Type) bool {
		if !lowering.keepingCallable(inside) || !lowering.keepingCallable(viewed) {
			// One callable side skips only signatures: storage falls through to its index/property comparison below.
			return lowering.sameKeepingWalkMode(inside, viewed, visited, true, nesting, true, false)
		}
		presentInside, presentViewed := lowering.present(inside), lowering.present(viewed)
		fromSignatures := lowering.checker.GetSignaturesOfType(presentInside, checker.SignatureKindCall)
		toSignatures := lowering.checker.GetSignaturesOfType(presentViewed, checker.SignatureKindCall)
		if len(fromSignatures) != 1 || len(toSignatures) != 1 ||
			len(lowering.checker.GetSignaturesOfType(presentInside, checker.SignatureKindConstruct)) != 0 ||
			len(lowering.checker.GetSignaturesOfType(presentViewed, checker.SignatureKindConstruct)) != 0 ||
			len(fromSignatures[0].TypeParameters()) != 0 || len(toSignatures[0].TypeParameters()) != 0 {
			return false
		}
		sameCallable := func(inside, viewed *checker.Type) bool {
			return lowering.callableKeeping(inside, viewed, toSignatures[0], visited, nesting)
		}
		fromThis, toThis := fromSignatures[0].ThisParameter(), toSignatures[0].ThisParameter()
		if (fromThis == nil) != (toThis == nil) {
			return false
		}
		if fromThis != nil &&
			!sameCallable(lowering.checker.GetTypeOfSymbol(fromThis), lowering.checker.GetTypeOfSymbol(toThis)) {
			return false
		}
		fromParameters, toParameters := fromSignatures[0].Parameters(), toSignatures[0].Parameters()
		if lowering.censusNeverRestSignature(toSignatures[0]) {
			toParameters = nil
		}
		// The callee never reads view parameters past its own; restCollectedOtherwise judges a rest.
		for index := 0; index < len(fromParameters) && index < len(toParameters); index++ {
			if !sameCallable(
				lowering.checker.GetTypeOfSymbol(fromParameters[index]),
				lowering.checker.GetTypeOfSymbol(toParameters[index]),
			) {
				return false
			}
		}
		if _, _, _, differs := lowering.restCollectedOtherwise(
			fromSignatures[0],
			toSignatures[0],
			sameCallable,
		); differs {
			return false
		}
		return sameCallable(
			lowering.checker.GetReturnTypeOfSignature(fromSignatures[0]),
			lowering.checker.GetReturnTypeOfSignature(toSignatures[0]),
		)
	}
	// Every storage frame enters the bound first, callable ones included: a function member whose
	// parameter holds its own union comes back here through callableKeeping's ordinary walk, whose
	// union block starts a fresh visited, so the bound is all that stops that lap (#ttq1599).
	ok, leave := nesting.from.enter(from)
	defer leave()
	if !ok {
		return false
	}
	ok, leave = nesting.to.enter(to)
	defer leave()
	if !ok {
		return false
	}
	if lowering.keepingCallable(from) && lowering.keepingCallable(to) {
		if singleCallable {
			return sameCallablePair(from, to)
		}
		// Multiple callable members use the callable contract's combined signature, pinned by
		// TestCallableContractP18, TestCallableContractReceiverEvaluatedOnce, TestCallableContractWideProducer
		// and TestCallableContractSpreadRefused; deleting a pin or loosening its contract owes this skip a review.
		// Narrowing to one member stops (TestUnionKeepingSeveralCallableGuardStop, the r6 guard probe);
		// lifting that stop must add row 6's comparison in the same head (#q6wf1bp).
		return true
	}
	// With only one callable side, compare its own properties too. This rests on row 13's reason:
	// optional_widening.go refuses a view property its structural source lacks (Language's w01, #q6wf1bp).
	// If that reason changes, this fall-through must change with it.
	same := func(inside, viewed *checker.Type) bool {
		if lowering.keepingCallable(inside) || lowering.keepingCallable(viewed) {
			return sameCallablePair(inside, viewed)
		}
		fromWeak, fromKnown := lowering.keepsWeak(inside)
		toWeak, toKnown := lowering.keepsWeak(viewed)
		return fromKnown &&
			toKnown &&
			fromWeak == toWeak &&
			lowering.sameKeepingWalkMode(inside, viewed, visited, true, nesting, true, false)
	}
	if from.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
		to.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
		(lowering.isArrayType(from) ||
			checker.IsTupleType(from) ||
			lowering.isLibraryType(from, "Map", "ReadonlyMap", "Set", "ReadonlySet")) {
		fromArguments, toArguments := lowering.typeArguments(from), lowering.typeArguments(to)
		if checker.IsTupleType(from) && lowering.isArrayType(to) && len(toArguments) == 1 {
			for _, element := range fromArguments {
				if !same(element, toArguments[0]) {
					return false
				}
			}
		} else {
			// Unequal tuple lengths are non-twins in all pairs; fixed longer views are unassignable, and optional extra
			// elements rest on row 13's missing-property rule.
			for index := 0; index < len(fromArguments) && index < len(toArguments); index++ {
				if !same(fromArguments[index], toArguments[index]) {
					return false
				}
			}
		}
	}
	if !lowering.sameLibraryTargetArguments(from, to, same) {
		return false
	}
	fromIndexes, toIndexes := lowering.checker.GetIndexInfosOfType(from), lowering.checker.GetIndexInfosOfType(to)
	if len(fromIndexes) == 0 && len(toIndexes) != 0 {
		for _, inside := range lowering.checker.GetPropertiesOfType(from) {
			if inside.Flags()&ast.SymbolFlagsMethod != 0 {
				continue
			}
			for _, viewed := range toIndexes {
				if !same(lowering.checker.GetTypeOfSymbol(inside), viewed.ValueType()) {
					return false
				}
			}
		}
	}
	for _, inside := range fromIndexes {
		for _, viewed := range toIndexes {
			if !same(inside.ValueType(), viewed.ValueType()) {
				return false
			}
		}
	}
	for _, viewed := range lowering.checker.GetPropertiesOfType(to) {
		inside := lowering.checker.GetPropertyOfType(from, viewed.Name())
		// The one skip left in storage mode: a view method over a source method isn't compared.
		// Comparing it through sameCallablePair stopped every async program (Promise<T> seen as
		// T | PromiseLike<T>, through then's generic signature) and arrays seen through unions, measured
		// Nov 16. A method holds no slot; what it reads lives in its declaring type's arguments, which
		// sameLibraryTargetArguments compares above for one library target, and Promise seen as
		// PromiseLike keeps the member-typed-any stop that function names (#3h04df3). A view method over a
		// source property is a stored closure called through its own slots, so it's compared like any
		// callable field (Held's read: (x: Weakly) => string seen as read(x: Strong)).
		if viewed.Flags()&ast.SymbolFlagsMethod != 0 && (inside == nil || inside.Flags()&ast.SymbolFlagsMethod != 0) {
			continue
		}
		// A missing source property is never read through this view: optional_widening.go refuses
		// such a structural widening first (Language's w01, #q6wf1bp); keep that rule and this skip together.
		if inside != nil && !same(lowering.checker.GetTypeOfSymbol(inside), lowering.checker.GetTypeOfSymbol(viewed)) {
			return false
		}
	}
	return true
}

// sameLibraryTargetArguments compares the type arguments of two references to one library-declared
// target. A library method holds no slot, but its declaring type's arguments describe what the value
// holds, and the method skips never compare them: Promise<Strong> seen as Promise<Weakly> lowered and
// read a strong payload as weak, with or without a union around it (#3h04df3, Language's b00 to b07).
// The same-target guard keeps non-twin pairs out, since storage mode pairs every member with every
// member. A target with any program declaration is left alone: that leans on a program augmenting a
// library interface being refused as a global augmentation today (t8 on #3h04df3), so read this again
// if that refusal lifts. Promise seen as PromiseLike is two targets and isn't judged here: t1 and t7 keep the
// member-typed-any stop on then, pinned by TestUnionKeepingPromiseLikeMemberAnyStop. Arrays, tuples,
// Map and Set are left to the walks' own reference comparisons. same is the calling walk's comparison.
func (lowering *lowering) sameLibraryTargetArguments(
	from, to *checker.Type,
	same func(inside, viewed *checker.Type) bool,
) bool {
	if from.ObjectFlags()&checker.ObjectFlagsReference == 0 ||
		to.ObjectFlags()&checker.ObjectFlagsReference == 0 ||
		from.Target() == nil ||
		from.Target() != to.Target() {
		return true
	}
	if lowering.isArrayType(from) ||
		checker.IsTupleType(from) ||
		lowering.isLibraryType(from, "Map", "ReadonlyMap", "Set", "ReadonlySet") {
		return true
	}
	symbol := from.Target().Symbol()
	if symbol == nil || len(symbol.Declarations()) == 0 {
		return true
	}
	for _, declaration := range symbol.Declarations() {
		if !load.IsLibrary(ast.GetSourceFileOfNode(declaration)) {
			return true
		}
	}
	fromArguments, toArguments := lowering.typeArguments(from), lowering.typeArguments(to)
	for index := 0; index < len(fromArguments) && index < len(toArguments); index++ {
		if !same(fromArguments[index], toArguments[index]) {
			return false
		}
	}
	return true
}

func (lowering *lowering) keepingCallable(proven *checker.Type) bool {
	present := lowering.present(proven)
	return present != nil && (len(lowering.checker.GetSignaturesOfType(present, checker.SignatureKindCall)) > 0 ||
		len(lowering.checker.GetSignaturesOfType(present, checker.SignatureKindConstruct)) > 0)
}

// callableKeeping is the slot comparison shared by the callable walk and its rest diagnostic.
func (lowering *lowering) callableKeeping(
	inside, viewed *checker.Type,
	signature *checker.Signature,
	visited map[[2]*checker.Type]bool,
	nesting *keepingNesting,
) bool {
	fromKept, _ := lowering.kept(inside)
	toKept, _ := lowering.kept(viewed)
	// A closure's slots have no dynamic type descriptor. Boxed unions and unboxed scalars
	// need an adapter; references share the union pointer `ABI`. Intrinsic callback adapters
	// instead call the source signature, not the library's wider view.
	if declaration := signature.Declaration(); declaration == nil ||
		!load.IsLibrary(ast.GetSourceFileOfNode(declaration)) {
		if fromKept == ir.Union && !toKept.IsReference() || toKept == ir.Union && !fromKept.IsReference() {
			return false
		}
	}
	return (fromKept == ir.Weak) == (toKept == ir.Weak) &&
		lowering.sameKeepingWalkMode(inside, viewed, visited, false, nesting, true, false)
}

// restCollectedOtherwise keeps the rest loop's bounds and comparisons in one place.
func (lowering *lowering) restCollectedOtherwise(
	from, to *checker.Signature,
	sameCallable func(*checker.Type, *checker.Type) bool,
) (element, parameter *checker.Type, position int, ok bool) {
	fromParameters, toParameters := from.Parameters(), to.Parameters()
	if len(toParameters) == 0 || !from.HasRestParameter() || lowering.censusNeverRestSignature(to) {
		return nil, nil, 0, false
	}
	rest := len(fromParameters) - 1
	restType := lowering.checker.GetTypeOfSymbol(fromParameters[rest])
	if !lowering.isArrayType(restType) {
		return nil, nil, 0, false
	}
	collected := len(toParameters)
	if to.HasRestParameter() {
		// A view rest before the function's own hands it that rest's element at every position.
		collected = max(collected, len(fromParameters))
	}
	for position := rest; position < collected; position++ {
		element, parameter := lowering.elementTypeOfArray(restType), lowering.checker.GetTypeAtPosition(to, position)
		if !sameCallable(element, parameter) {
			return element, parameter, position, true
		}
	}
	return nil, nil, 0, false
}

// restElementHeldOtherwise names only a top-level rest mismatch. A nested rest keeps
// the existing wording, and overloaded callable views are not described by one signature.
func (lowering *lowering) restElementHeldOtherwise(
	from, to *checker.Type,
) (element, parameter *checker.Type, position int, ok bool) {
	presentFrom, presentTo := lowering.present(from), lowering.present(to)
	if presentFrom == nil || presentTo == nil {
		return nil, nil, 0, false
	}
	fromSignatures := lowering.checker.GetSignaturesOfType(presentFrom, checker.SignatureKindCall)
	toSignatures := lowering.checker.GetSignaturesOfType(presentTo, checker.SignatureKindCall)
	if len(fromSignatures) != 1 || len(toSignatures) != 1 {
		return nil, nil, 0, false
	}
	visited := map[[2]*checker.Type]bool{{presentFrom, presentTo}: true}
	nesting := &keepingNesting{}
	return lowering.restCollectedOtherwise(fromSignatures[0], toSignatures[0], func(inside, viewed *checker.Type) bool {
		return lowering.callableKeeping(inside, viewed, toSignatures[0], visited, nesting)
	})
}

// callableBoxedSplit names the first slot of a callable seen through one call signature that one side holds
// as a boxed union and the other unboxed, the pair callableKeeping turns down before it weighs Weak: a
// parameter in the walk's order, then the result, judged by the view's declaration as callableKeeping
// judges it. A closure's slots carry no type descriptor, so the two need an adapter nobody has built, and
// the weak sentence named the wrong cause for them (#bjtwhg8, five sites in tsc). slot is "result"
// or "parameter <name>", own and viewed that slot's two types.
func (lowering *lowering) callableBoxedSplit(from, to *checker.Type) (slot string, own, viewed *checker.Type, ok bool) {
	presentFrom, presentTo := lowering.present(from), lowering.present(to)
	if presentFrom == nil || presentTo == nil {
		return "", nil, nil, false
	}
	fromSignatures := lowering.checker.GetSignaturesOfType(presentFrom, checker.SignatureKindCall)
	toSignatures := lowering.checker.GetSignaturesOfType(presentTo, checker.SignatureKindCall)
	if len(fromSignatures) != 1 || len(toSignatures) != 1 {
		return "", nil, nil, false
	}
	if declaration := toSignatures[0].Declaration(); declaration != nil &&
		load.IsLibrary(ast.GetSourceFileOfNode(declaration)) {
		return "", nil, nil, false
	}
	split := func(inside, viewed *checker.Type) bool {
		fromKept, _ := lowering.kept(inside)
		toKept, _ := lowering.kept(viewed)
		return fromKept == ir.Union && !toKept.IsReference() || toKept == ir.Union && !fromKept.IsReference()
	}
	fromParameters, toParameters := fromSignatures[0].Parameters(), toSignatures[0].Parameters()
	if lowering.censusNeverRestSignature(toSignatures[0]) {
		toParameters = nil
	}
	for index := 0; index < len(fromParameters) && index < len(toParameters); index++ {
		if inside, seen := lowering.checker.GetTypeOfSymbol(
			fromParameters[index],
		), lowering.checker.GetTypeOfSymbol(toParameters[index]); split(inside, seen) {
			return "parameter " + toParameters[index].Name(), inside, seen, true
		}
	}
	if inside, seen := lowering.checker.GetReturnTypeOfSignature(
		fromSignatures[0],
	), lowering.checker.GetReturnTypeOfSignature(toSignatures[0]); split(inside, seen) {
		return "result", inside, seen, true
	}
	return "", nil, nil, false
}

// boxedOrNot says how a callable's slot holds a type, for callableBoxedSplit's words.
func (lowering *lowering) boxedOrNot(proven *checker.Type) string {
	if kept, _ := lowering.kept(proven); kept == ir.Union {
		return lowering.checker.TypeToString(proven) + ", held as a boxed union,"
	}
	return lowering.checker.TypeToString(proven) + ", held unboxed,"
}

// restHiddenByView reports whether a function with a rest parameter, seen as viewed through its
// signature to, would be seen through a view with no rest. Every fixed view can be widened by arity in
// the next view, (a: string) => string seen as (a: string, b: number) => string, and that relation no
// longer shows the rest, while the closure underneath still collects every argument raw (copyRest). So
// the rest is judged only while the type still shows it, and a view that hides it is NotYet: Language's
// h1 to h3 on #2t3h708, where h3's zero-parameter view reached the closure through a mismatched function
// pointer. A library view hides it too (a rest function handed to map's callback), and so does a host
// function's own rest. The one road kept is #995spev's: setTimeout or clearTimeout read as a value into
// its ruled view exactly (nodeTimerView), whose forwarder closure stops past the arguments it forwards
// (ir.HostForwardStop), so a later widening stops loudly. Calling through the callee's own layout is
// #8q1pjsp's lift.
func (lowering *lowering) restHiddenByView(from, to *checker.Signature, viewed *checker.Type) bool {
	if !from.HasRestParameter() || to.HasRestParameter() {
		return false
	}
	// bind's result, (...args: B) => R with B a fixed-length tuple ([] or [third: string]), takes a
	// fixed count: its value is lowering's own bound closure over a target with no rest, since bind of a
	// rest function is refused (lowering_function_bind.go), and that target drops what a wider view adds. A
	// program closure whose rest is a tuple stays judged: copyRest would still collect the extra raw.
	if declaration := from.Declaration(); declaration != nil && load.IsLibrary(ast.GetSourceFileOfNode(declaration)) {
		if parameters := from.Parameters(); len(parameters) > 0 {
			if rest := lowering.checker.GetTypeOfSymbol(parameters[len(parameters)-1]); checker.IsTupleType(rest) &&
				checker.CombinedFlagsOfTupleType(rest.TargetTupleType())&checker.ElementFlagsVariable == 0 {
				return false
			}
		}
	}
	if declaration := from.Declaration(); declaration != nil &&
		declaration.Name() != nil &&
		load.IsNodeLibrary(ast.GetSourceFileOfNode(declaration)) {
		// By the declaration's own name: setTimeout's symbol also holds its __promisify__ namespace.
		name := map[string]string{
			"setTimeout":   nodeSetTimeoutName,
			"clearTimeout": nodeClearTimeoutName,
		}[declaration.Name().Text()]
		if name != "" && lowering.nodeTimerView(viewed, name) {
			return false
		}
	}
	return true
}

// restAdapterCallback reports whether node is a function literal written as the callback argument of a
// call to an adapter on restAdapters: an arrow or a function expression, through parentheses only (never
// a cast, satisfies, a conditional or a binding), as the first argument of a method call on an array
// whose resolved signature the library declares. Such a literal has never been seen through any type
// but the library's parameter, and only the adapter calls it.
func (lowering *lowering) restAdapterCallback(node *ast.Node) bool {
	literal := ast.SkipParentheses(node)
	if literal.Kind != ast.KindArrowFunction && literal.Kind != ast.KindFunctionExpression {
		return false
	}
	argument := literal
	for argument.Parent != nil && argument.Parent.Kind == ast.KindParenthesizedExpression {
		argument = argument.Parent
	}
	call := argument.Parent
	if call == nil || call.Kind != ast.KindCallExpression {
		return false
	}
	arguments := call.AsCallExpression().Arguments
	if arguments == nil || len(arguments.Nodes) == 0 || arguments.Nodes[0] != argument {
		return false
	}
	callee := ast.SkipParentheses(call.AsCallExpression().Expression)
	if callee.Kind != ast.KindPropertyAccessExpression || callee.AsPropertyAccessExpression().QuestionDotToken != nil {
		return false
	}
	if _, listed := restAdapters[callee.Name().Text()]; !listed {
		return false
	}
	signature := lowering.checker.GetResolvedSignature(call)
	return lowering.isArrayType(
		lowering.checker.GetNonNullableType(
			lowering.checker.GetTypeAtLocation(callee.AsPropertyAccessExpression().Expression),
		),
	) && signature != nil && librarySignature(signature)
}

// restHiddenWithin reports whether a value of type from, seen as type to, hides a rest from the next
// view anywhere inside it: a function at the top, a field or method, an element, map key or value, a
// result, or a parameter. A parameter carries its value the other way, so there the view's side is the
// value's (flipped): setTimeout's own callback `(...args) => void` seen as `(label?: unknown) => void`
// takes the program's fixed callback, which is safe, while a source taking `(a: string) => void` seen
// as taking `(...items: string[]) => void` would call a rest closure through a fixed type. Every pair
// of call signatures is judged, overloads included. Only a method the library declares on both sides
// is passed over, its member read off its own object, which the runtime dispatches by name.
// Mutates: visited is the walk's set of pairs judged, shared with every call the walk makes, so each pair is judged
// once.
func (lowering *lowering) restHiddenWithin(from, to *checker.Type, flipped bool, visited map[restHiddenPair]bool) bool {
	if from == nil || to == nil || from == to || visited[restHiddenPair{from, to, flipped}] {
		return false
	}
	visited[restHiddenPair{from, to, flipped}] = true
	// A union or an intersection on either side is judged member by member, undefined and null aside,
	// before present (which answers nil for a union of two values): a value seen as
	// ((a: string) => string) | ((a: number) => number) has no call signature of the whole, but a later
	// view or narrowing reaches each member (Language's e3 on #2t3h708).
	for _, side := range []*checker.Type{from, to} {
		if side.Flags()&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) == 0 {
			continue
		}
		for _, member := range side.Types() {
			if member.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsNull) != 0 {
				continue
			}
			if side == from && lowering.restHiddenWithin(member, to, flipped, visited) ||
				side == to && lowering.restHiddenWithin(from, member, flipped, visited) {
				return true
			}
		}
		return false
	}
	presentFrom, presentTo := lowering.present(from), lowering.present(to)
	if presentFrom == nil || presentTo == nil || presentFrom == presentTo {
		return false
	}
	if fromElement, toElement := lowering.recordElement(presentFrom), lowering.recordElement(
		presentTo,
	); fromElement != nil && toElement != nil {
		return lowering.restHiddenWithin(fromElement, toElement, flipped, visited)
	}
	fromSignatures := lowering.checker.GetSignaturesOfType(presentFrom, checker.SignatureKindCall)
	toSignatures := lowering.checker.GetSignaturesOfType(presentTo, checker.SignatureKindCall)
	switch {
	case len(fromSignatures) > 0 && len(toSignatures) > 0:
		for _, source := range fromSignatures {
			for _, view := range toSignatures {
				if flipped && lowering.restHiddenByView(view, source, presentFrom) ||
					!flipped && lowering.restHiddenByView(source, view, presentTo) {
					return true
				}
				sourceParameters, viewParameters := source.Parameters(), view.Parameters()
				for index := 0; index < len(sourceParameters) && index < len(viewParameters); index++ {
					if lowering.restHiddenWithin(
						lowering.checker.GetTypeOfSymbol(sourceParameters[index]),
						lowering.checker.GetTypeOfSymbol(viewParameters[index]),
						!flipped,
						visited,
					) {
						return true
					}
				}
				if lowering.restHiddenWithin(
					lowering.checker.GetReturnTypeOfSignature(source),
					lowering.checker.GetReturnTypeOfSignature(view),
					flipped,
					visited,
				) {
					return true
				}
			}
		}
	case presentFrom.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
		presentTo.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
		(lowering.isArrayType(presentFrom) ||
			checker.IsTupleType(presentFrom) ||
			lowering.isLibraryType(presentFrom, "Map", "ReadonlyMap", "Set", "ReadonlySet")):
		fromArguments, toArguments := lowering.typeArguments(presentFrom), lowering.typeArguments(presentTo)
		for index := 0; index < len(fromArguments) && index < len(toArguments); index++ {
			if lowering.restHiddenWithin(fromArguments[index], toArguments[index], flipped, visited) {
				return true
			}
		}
	default:
		for _, viewed := range lowering.checker.GetPropertiesOfType(presentTo) {
			inside := lowering.checker.GetPropertyOfType(presentFrom, viewed.Name())
			if inside == nil || libraryDeclaredMethod(inside) && libraryDeclaredMethod(viewed) {
				// A method the library declares on both sides is its member read off its own object (an
				// array's splice overloads against a tuple's), which the runtime dispatches by name. A
				// function value is never let through this way, whatever types it was seen through.
				continue
			}
			if lowering.restHiddenWithin(
				lowering.checker.GetTypeOfSymbol(inside),
				lowering.checker.GetTypeOfSymbol(viewed),
				flipped,
				visited,
			) {
				return true
			}
		}
	}
	return false
}

// tupleSeenAsArray finds, in a value of type from seen as type to, the first tuple seen as an array:
// at the top, or as an element, field, map key or value, parameter or result, all the way down as
// sameKeeping walks. It returns the tuple's type and the array's, or nils.
// Mutates: visited is the walk's set of pairs met, shared with every call the walk makes, so each pair is met once.
func (lowering *lowering) tupleSeenAsArray(
	from *checker.Type,
	to *checker.Type,
	visited map[[2]*checker.Type]bool,
) (*checker.Type, *checker.Type) {
	presentFrom, presentTo := lowering.present(from), lowering.present(to)
	if presentFrom == nil ||
		presentTo == nil ||
		presentFrom == presentTo ||
		visited[[2]*checker.Type{presentFrom, presentTo}] {
		return nil, nil
	}
	visited[[2]*checker.Type{presentFrom, presentTo}] = true
	if checker.IsTupleType(presentFrom) && !checker.IsTupleType(presentTo) {
		return presentFrom, presentTo
	}
	fromSignatures := lowering.checker.GetSignaturesOfType(presentFrom, checker.SignatureKindCall)
	toSignatures := lowering.checker.GetSignaturesOfType(presentTo, checker.SignatureKindCall)
	switch {
	case len(fromSignatures) > 0 && len(toSignatures) > 0:
		// A function is handed the other's arguments, and its results are seen as the other's.
		fromParameters, toParameters := fromSignatures[0].Parameters(), toSignatures[0].Parameters()
		if lowering.censusNeverRestSignature(toSignatures[0]) {
			toParameters = nil
		}
		for index := 0; index < len(fromParameters) && index < len(toParameters); index++ {
			if tuple, array := lowering.tupleSeenAsArray(
				lowering.checker.GetTypeOfSymbol(toParameters[index]),
				lowering.checker.GetTypeOfSymbol(fromParameters[index]),
				visited,
			); tuple != nil {
				return tuple, array
			}
		}
		return lowering.tupleSeenAsArray(
			lowering.checker.GetReturnTypeOfSignature(fromSignatures[0]),
			lowering.checker.GetReturnTypeOfSignature(toSignatures[0]),
			visited,
		)
	case presentFrom.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
		presentTo.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
		(lowering.isArrayType(presentFrom) ||
			checker.IsTupleType(presentFrom) ||
			lowering.isLibraryType(presentFrom, "Map", "ReadonlyMap", "Set", "ReadonlySet")):
		fromArguments, toArguments := lowering.typeArguments(presentFrom), lowering.typeArguments(presentTo)
		if checker.IsTupleType(presentFrom) && lowering.isArrayType(presentTo) {
			return presentFrom, presentTo
		}
		for index := 0; index < len(fromArguments) && index < len(toArguments); index++ {
			if tuple, array := lowering.tupleSeenAsArray(
				fromArguments[index],
				toArguments[index],
				visited,
			); tuple != nil {
				return tuple, array
			}
		}
	default:
		for _, viewed := range lowering.checker.GetPropertiesOfType(presentTo) {
			if viewed.Flags()&ast.SymbolFlagsMethod != 0 {
				continue
			}
			if inside := lowering.checker.GetPropertyOfType(presentFrom, viewed.Name()); inside != nil {
				if tuple, array := lowering.tupleSeenAsArray(
					lowering.checker.GetTypeOfSymbol(inside),
					lowering.checker.GetTypeOfSymbol(viewed),
					visited,
				); tuple != nil {
					return tuple, array
				}
			}
		}
	}
	return nil, nil
}

// present is a type without undefined, and a Weak's narrowing without its brand: the one object,
// array, map or function type it is, or nil when it's none or several.
func (lowering *lowering) present(proven *checker.Type) *checker.Type {
	defined := proven
	if proven.Flags()&checker.TypeFlagsUnion != 0 {
		var only *checker.Type
		for _, member := range proven.Types() {
			if member.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsNull) != 0 {
				continue
			}
			if only != nil {
				return nil
			}
			only = member
		}
		if only == nil {
			return nil
		}
		defined = only
	}
	if target := lowering.weakTarget(defined); target != nil {
		defined = target
	}
	if defined.Flags()&checker.TypeFlagsObject == 0 {
		return nil
	}
	return defined
}

// keepsWeak reads retention from Weak brands without representation's checker relations.
func (lowering *lowering) keepsWeak(proven *checker.Type) (weak, known bool) {
	if proven == nil {
		return false, false
	}
	if lowering.weakTarget(proven) != nil {
		return true, true
	}
	concrete := lowering.concrete(proven)
	// concrete preserves nil input and can substitute a nil target from an incomplete mapper.
	if concrete == nil {
		return false, false
	}
	if concrete.Flags()&checker.TypeFlagsTypeParameter != 0 {
		return lowering.substitution[concrete] == ir.Weak, true
	}
	if concrete.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range concrete.Types() {
			if lowering.weakTarget(member) != nil {
				return true, true
			}
		}
	}
	return false, true
}

// kept is how an element or a map's value of a type is kept: as its representation, except that one
// narrowed from a Weak (Node & WeakBrand, as filter(x => x !== undefined) or every leaves an array of
// Weak<Node>) is still a Weak, a handle, since that's what the array holds.
func (lowering *lowering) kept(proven *checker.Type) (ir.Type, bool) {
	if lowering.weakTarget(proven) != nil {
		return ir.Weak, true
	}
	return lowering.representation(proven)
}

// typeArguments is a generic type's arguments, Map<K, V>'s K and V, through a Weak's narrowing
// (Map<K, V> & WeakBrand), or nil for a type that has none.
func (lowering *lowering) typeArguments(proven *checker.Type) []*checker.Type {
	generic := proven
	if target := lowering.weakTarget(proven); target != nil {
		generic = target
	}
	if generic.Flags()&checker.TypeFlagsObject == 0 || generic.ObjectFlags()&checker.ObjectFlagsReference == 0 {
		return nil
	}
	return lowering.checker.GetTypeArguments(generic)
}

// weakTarget is the Target of Target & WeakBrand, the present half of a Weak<Target>, or nil for
// any other type.
func (lowering *lowering) weakTarget(proven *checker.Type) *checker.Type {
	if proven.Flags()&checker.TypeFlagsIntersection == 0 {
		return nil
	}
	var target *checker.Type
	branded := false
	for _, member := range proven.Types() {
		if symbol := member.Symbol(); symbol != nil &&
			symbol.Name() == "WeakBrand" &&
			len(symbol.Declarations()) > 0 &&
			load.IsPrelude(ast.GetSourceFileOfNode(symbol.Declarations()[0])) {
			branded = true
		} else if target == nil {
			target = member
		} else {
			return nil
		}
	}
	if !branded {
		return nil
	}
	return target
}
