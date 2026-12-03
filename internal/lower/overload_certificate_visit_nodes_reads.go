package lower

import (
	"errors"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
)

// Road B of #y533kt6 (Adamic's ruling, with Language's two musts and her generic-reader must): a call the
// guarded-array certificate serves whose claim TOut has a membership-only contract is served by its reads.
// Its NodeArray<Node> is handed back as the call's NodeArray<TOut>, with no program-wide condition on the
// views the program holds, and every element read that uses an element as TOut, or as anything narrower than
// Node, is checked against that type's contract where it's handed out, never by calling test: its kind or
// typeof when the contract is membership-only, or the whole contract, getters refused, when it isn't (Adamic's
// ruling on core.ts:326, overloadGuardedElementCheck). A read typed
// Node or wider trusts only Nodeness, which the implementation's own NodeArray<Node> holds; narrowing from
// Node to TOut goes through family 1's checked kind view, :258's proof in .a, or a checked predicate
// (#jqf1drp), each checked on its own road.
//
// The demand is static, by the read's element type, never V3's reach (#6wfvfhm): V3 demands a read by the
// allocations a view origin reaches, which for this result are the ones visitArrayWorker builds with slice
// and push, so a view of it would stop its own producer (step 0, J-xp3e4x6). Here a read is keyed by its
// element type alone (overloadGuardedKeyed), as a NodeArray tuple position's read is checked wherever it's
// lowered (ir.ViewElement's Position). A copy keeps a keyed element type, so slice, spread, concat and
// filter's result are checked at their own reads; includes, indexOf and join hand nothing to program code.
// The roads that hand an element to program code with no read of their own, sort's and toSorted's
// comparator, flatMap's callback and a Set built from the array, stop (overloadGuardedEscape).

// overloadGuardedReadClaim is one claim the read key holds: its TOut, or nil when the call's TOut holds a
// type parameter, and the element its test takes, Node for tsc's visitNodes, which every element is.
type overloadGuardedReadClaim struct {
	target, base *checker.Type
}

// overloadGuardedReadKey is which element reads road B checks, collected once per lowering, before any read
// lowers, from every call in the program whose resolved overload has the certificate's shape and whose claim
// it can name. It's wider than the calls a lowering serves, never narrower, so a read is never left out
// because the call it reads from lowered after it.
type overloadGuardedReadKey struct {
	claims  []overloadGuardedReadClaim
	related map[*checker.Type]bool
}

// overloadGuardedReadKeyOf walks the program's own files, as overloadGuardedViewsOf does, once per lowering.
func (lowering *lowering) overloadGuardedReadKeyOf() *overloadGuardedReadKey {
	if lowering.overloadGuardedReads != nil {
		return lowering.overloadGuardedReads
	}
	outerMapper := lowering.typeMapper
	defer func() { lowering.typeMapper = outerMapper }()
	lowering.typeMapper = nil
	key := &overloadGuardedReadKey{related: map[*checker.Type]bool{}}
	shapes := map[*ast.Node]*overloadGuardedArray{}
	seen := map[[2]*checker.Type]bool{}
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindCallExpression {
			if claim, found := lowering.overloadGuardedReadClaimAt(node, shapes); found {
				pair := [2]*checker.Type{claim.target, claim.base}
				if !seen[pair] {
					seen[pair] = true
					key.claims = append(key.claims, claim)
				}
			}
		}
		return node.ForEachChild(visit)
	}
	for _, file := range lowering.program.SourceFiles() {
		if load.IsNodeLibrary(file) ||
			strings.HasPrefix(file.FileName().AsString(), "bundled:///node/node_modules/undici-types/") {
			continue
		}
		file.AsNode().ForEachChild(visit)
	}
	lowering.overloadGuardedReads = key
	return key
}

// overloadGuardedReadClaimAt is the claim at node, a call, when its resolved overload has the certificate's
// shape and its test claims a membership the certificate can name. shapes caches each overload's shape.
//
// Mutates: shapes is the walk's cache of each overload's shape, shared by every call it judges so an
// overload is judged once.
func (lowering *lowering) overloadGuardedReadClaimAt(
	node *ast.Node,
	shapes map[*ast.Node]*overloadGuardedArray,
) (overloadGuardedReadClaim, bool) {
	resolved := lowering.checker.GetResolvedSignature(node)
	if resolved == nil {
		return overloadGuardedReadClaim{}, false
	}
	overload := resolved.Declaration()
	if overload == nil || overload.Kind != ast.KindFunctionDeclaration || overload.Body() != nil {
		return overloadGuardedReadClaim{}, false
	}
	shape, judged := shapes[overload]
	if !judged {
		if guarded, found := lowering.overloadGuardedArrayOf(lowering.censusImplementation(overload), overload); found {
			shape = &guarded
		}
		shapes[overload] = shape
	}
	if shape == nil {
		return overloadGuardedReadClaim{}, false
	}
	target, base, why := lowering.overloadGuardedClaim(*shape, resolved)
	if why != "" {
		return overloadGuardedReadClaim{}, false
	}
	if lowering.mentionsTypeParameter(target, map[*checker.Type]bool{}) {
		return overloadGuardedReadClaim{base: base}, true
	}
	if _, named := lowering.overloadGuardedMembership(target); !named {
		return overloadGuardedReadClaim{}, false
	}
	return overloadGuardedReadClaim{target: target, base: base}, true
}

// overloadGuardedKeyed is whether a read of element is checked. Language's must keeps V3's own clause: a read
// whose element type holds a type parameter, any or unknown is keyed whatever it relates to, since a generic
// reader, `first<T>(xs: readonly T[])` over a NodeArray<Identifier> result, reads at T. A lowered read is
// asked at its instance's type, since its callers read under the instance's mapper (concrete), so first's
// read is at Identifier and keyed by the relation below; the clause holds a type the instance doesn't fix,
// failing closed. Otherwise it's keyed
// when it relates to a claim's TOut by assignment either way (elementKeyed's relation), or, for a claim whose
// TOut holds a type parameter, when it's narrower than that claim's element, and the claim's element, Node,
// isn't assignable to it: a read at Node or wider claims nothing a NodeArray<Node> doesn't hold.
func (lowering *lowering) overloadGuardedKeyed(element *checker.Type) bool {
	key := lowering.overloadGuardedReadKeyOf()
	if len(key.claims) == 0 {
		return false
	}
	if element.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown) != 0 ||
		lowering.mentionsTypeParameter(element, map[*checker.Type]bool{}) {
		return true
	}
	if related, known := key.related[element]; known {
		return related
	}
	related := false
	for _, claim := range key.claims {
		if claim.base == nil || lowering.checker.IsTypeAssignableTo(claim.base, element) {
			continue
		}
		if claim.target == nil {
			related = lowering.checker.IsTypeAssignableTo(element, claim.base)
		} else {
			related = lowering.checker.IsTypeAssignableTo(claim.target, element) ||
				lowering.checker.IsTypeAssignableTo(element, claim.target)
		}
		if related {
			break
		}
	}
	key.related[element] = related
	return related
}

// overloadGuardedReadElement is the element type of target, an array or a NodeArray, or of each member of
// a union of them when they all hold one element type. A NodeArray read as NodeArray<E> & readonly [T1..Tn]
// is nodeArrayTupleRead's, whose positions are checked wherever they're read, so it answers nil, as it does
// for anything else. A union whose members hold different element types answers nil and mixed when any of
// those element types is keyed. When none is, no member's read would be checked on its own, so the union's
// read is no keyed read either and answers nil: core.ts's flatten at string, string[][] | readonly (string |
// readonly string[] | undefined)[], reads nothing a claim is about.
func (lowering *lowering) overloadGuardedReadElement(target *checker.Type) (element *checker.Type, mixed bool) {
	of := func(member *checker.Type) *checker.Type {
		if lowering.isArrayType(member) {
			return lowering.elementTypeOfArray(member)
		}
		if _, isTuple := lowering.nodeArrayTuple(member); isTuple {
			return nil
		}
		if _, held, known := lowering.nodeArrayLayoutOf(member); known {
			return held
		}
		return nil
	}
	if target.Flags()&checker.TypeFlagsUnion == 0 {
		return of(target), false
	}
	var held []*checker.Type
	for _, member := range target.Types() {
		if element := of(member); element != nil {
			held = append(held, element)
		}
	}
	for _, each := range held {
		if each != held[0] {
			for _, element := range held {
				if lowering.overloadGuardedKeyed(lowering.concrete(element)) {
					return nil, true
				}
			}
			return nil, false
		}
	}
	if len(held) == 0 {
		return nil, false
	}
	return held[0], false
}

// overloadGuardedReadWords opens every stop a keyed read says.
const overloadGuardedReadWords = "an element read, in a program with a NodeArray result certified by its reads, "

// overloadGuardedElementCheck is the check a keyed element read hands out through, or nil when the read
// isn't keyed: the contract of the read's element type. A membership-only contract reads the kind or the
// representation alone. Any other checkable contract is checked whole, as V3 checks it (Adamic's ruling on
// the two units at core.ts:326, J-d8nzhjd), unless it reads an accessor: a V3 read must never run a getter,
// so a contract whose types declare one stops here, and one reading a field an accessor in the program is
// named stops once lowering is done (refuseOverloadGuardedGetters). Neither check calls program code. An any
// or unknown element's check admits every value (V3's Contract 0), so its read is the array's own,
// unchecked. A keyed read whose contract can't be checked stops, as does a read through a union of arrays
// holding different element types one of which is keyed.
func (lowering *lowering) overloadGuardedElementCheck(node, source *ast.Node) (*ir.ViewElementCheck, error) {
	if len(lowering.overloadGuardedReadKeyOf().claims) == 0 {
		return nil, nil
	}
	target := lowering.checker.GetNonNullableType(lowering.concrete(lowering.checker.GetTypeAtLocation(source)))
	element, mixed := lowering.overloadGuardedReadElement(target)
	if mixed {
		return nil, lowering.notYet(node, overloadGuardedReadWords+
			"through a union of arrays holding different elements, "+
			lowering.checker.TypeToString(target))
	}
	if element == nil {
		return nil, nil
	}
	element = lowering.concrete(element)
	if !lowering.overloadGuardedKeyed(element) || element.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown) != 0 {
		return nil, nil
	}
	id, viewContractError := lowering.viewContract(node, element)
	if viewContractError != nil {
		return nil, viewContractError
	}
	var overloadGuardedInhabitedError error
	// Members tsc reduced to never hold no value, and their field-less contracts would match any object, so
	// they're dropped before the contract is judged, never kept as a match.
	if id, overloadGuardedInhabitedError = lowering.overloadGuardedInhabited(
		node,
		element,
		id,
	); overloadGuardedInhabitedError != nil {
		return nil, overloadGuardedInhabitedError
	}
	if !elementContractCheckable(lowering.result, id, map[ir.ViewContractID]bool{}) {
		return nil, lowering.notYet(
			node,
			overloadGuardedReadWords+"at "+lowering.checker.TypeToString(element)+", whose contract can't be checked",
		)
	}
	if !overloadGuardedMembershipOnly(lowering.result, id, map[ir.ViewContractID]bool{}) {
		if accessor := lowering.overloadGuardedAccessor(id); accessor != "" {
			return nil, lowering.notYet(node, overloadGuardedReadWords+
				"at "+
				lowering.checker.TypeToString(element)+
				", whose full contract reads an accessor, "+
				accessor)
		}
		if fieldless := overloadGuardedFieldless(lowering.result, id, map[ir.ViewContractID]bool{}); fieldless != "" {
			return nil, lowering.notYet(node, overloadGuardedReadWords+
				"at "+
				lowering.checker.TypeToString(element)+
				", whose full contract holds "+
				fieldless+
				", an object with no field, which any object would match")
		}
		lowering.overloadGuardedFullReads = append(
			lowering.overloadGuardedFullReads,
			overloadGuardedFullRead{node: node, contract: id, element: lowering.checker.TypeToString(element)},
		)
	}
	return &ir.ViewElementCheck{
		Contract:  id,
		Where:     lowering.program.Where(node),
		View:      elementReadView(node, source),
		ViewType:  lowering.checker.TypeToString(element),
		Certified: true,
	}, nil
}

// overloadGuardedFullRead is a keyed read checked by its element's whole contract, which
// refuseOverloadGuardedGetters judges once every accessor in the program is known.
type overloadGuardedFullRead struct {
	node     *ast.Node
	contract ir.ViewContractID
	element  string
}

// overloadGuardedInhabited is contract id of element, a union's, with every member tsc reduced to never left
// out (reducedNeverIntersection), as a contract of its own beside the shared one, or id itself when no member
// is: core.ts's map reads destructuring.ts's element unions, whose distributed intersections leave dozens of
// never members among the node interfaces (probe J-1ek3tf4). A member is left out only when every type its
// contract was built for is such a reduction, and an intersection whose reduction tsc hasn't computed is
// kept, so its field-less contract stops the read (overloadGuardedFieldless) rather than match. A union with
// no member left stops.
func (lowering *lowering) overloadGuardedInhabited(
	node *ast.Node,
	element *checker.Type,
	id ir.ViewContractID,
) (ir.ViewContractID, error) {
	if element.Flags()&checker.TypeFlagsUnion == 0 ||
		id <= 0 ||
		int(id) > len(lowering.result.ViewContracts) ||
		lowering.result.ViewContracts[id-1].Kind != ir.ViewUnion {
		return id, nil
	}
	types := map[ir.ViewContractID][]*checker.Type{}
	for typeId, contract := range lowering.result.ViewContractTypes {
		if target := lowering.viewContractTargets[typeId]; target != nil {
			types[contract] = append(types[contract], target)
		}
	}
	union := lowering.result.ViewContracts[id-1]
	var kept []ir.ViewContractID
	for _, member := range union.Members {
		never := len(types[member]) != 0
		for _, target := range types[member] {
			never = never && reducedNeverIntersection(target)
		}
		if !never {
			kept = append(kept, member)
		}
	}
	if len(kept) == len(union.Members) {
		return id, nil
	}
	if len(kept) == 0 {
		return 0, lowering.notYet(node, overloadGuardedReadWords+
			"at "+
			lowering.checker.TypeToString(element)+
			", a union every member of which tsc reduced to never")
	}
	union.Members = kept
	lowering.result.ViewContracts = append(lowering.result.ViewContracts, union)
	return ir.ViewContractID(len(lowering.result.ViewContracts)), nil
}

// overloadGuardedFieldless names the first object contract with no field that id's graph holds as the root or
// as a union's member, or "": V3's match takes such a contract as any object, so a union holding one would pass
// whatever it's handed, a member tsc reduced to never that overloadGuardedInhabited couldn't drop, or a {} or
// empty interface arm. A field typed object or {} on its own admits any object as its type does, so it isn't
// named; a class's or a fixed tuple's contract is checked otherwise and isn't either.
//
// Mutates: seen is the walk's set of contracts already asked, shared with every call it makes so a recursive
// contract is asked once.
func overloadGuardedFieldless(program *ir.Program, id ir.ViewContractID, seen map[ir.ViewContractID]bool) string {
	fieldless := func(id ir.ViewContractID) bool {
		if id <= 0 || int(id) > len(program.ViewContracts) {
			return false
		}
		contract := program.ViewContracts[id-1]
		return contract.Kind == ir.ViewObject &&
			len(contract.Fields) == 0 &&
			contract.NominalClass == 0 &&
			!contract.FixedTuple
	}
	if len(seen) == 0 && fieldless(id) {
		return program.ViewContracts[id-1].Name
	}
	if id <= 0 || int(id) > len(program.ViewContracts) || seen[id] {
		return ""
	}
	seen[id] = true
	contract := program.ViewContracts[id-1]
	for _, member := range contract.Members {
		if fieldless(member) {
			return program.ViewContracts[member-1].Name
		}
		if name := overloadGuardedFieldless(program, member, seen); name != "" {
			return name
		}
	}
	for _, field := range contract.Fields {
		if name := overloadGuardedFieldless(program, field.Contract, seen); name != "" {
			return name
		}
	}
	return ""
}

// overloadGuardedAccessor names the first accessor a type of contract id's graph declares, Type.name, or ""
// when none does: a field the contract reads that is an accessor, or a getter on a class's prototype, either
// of which a whole-contract check could run. The graph is the contract, its fields' contracts and its union
// members', each mapped back to the types viewContract built it for.
func (lowering *lowering) overloadGuardedAccessor(id ir.ViewContractID) string {
	types := map[ir.ViewContractID][]int{}
	for typeId, contract := range lowering.result.ViewContractTypes {
		types[contract] = append(types[contract], typeId)
	}
	seen := map[ir.ViewContractID]bool{}
	var walk func(id ir.ViewContractID) string
	walk = func(id ir.ViewContractID) string {
		if id <= 0 || int(id) > len(lowering.result.ViewContracts) || seen[id] {
			return ""
		}
		seen[id] = true
		for _, typeId := range types[id] {
			target := lowering.viewContractTargets[typeId]
			if target == nil || target.Flags()&checker.TypeFlagsObject == 0 {
				continue
			}
			for _, property := range lowering.checker.GetPropertiesOfType(target) {
				if property.Flags&(ast.SymbolFlagsGetAccessor|ast.SymbolFlagsSetAccessor) != 0 {
					return lowering.checker.TypeToString(target) + "." + property.Name
				}
			}
		}
		contract := lowering.result.ViewContracts[id-1]
		for _, field := range contract.Fields {
			if accessor := walk(field.Contract); accessor != "" {
				return accessor
			}
		}
		for _, member := range contract.Members {
			if accessor := walk(member); accessor != "" {
				return accessor
			}
		}
		return ""
	}
	return walk(id)
}

// refuseOverloadGuardedGetters is Adamic's getter condition for the whole-contract reads, judged once
// lowering is done, when owned names every accessor a class or an accessor literal in the program holds
// (finishAccessors). A type can declare a field as data while an object literal holding it defines a getter
// of that name, and V3's field read of such an object reads the getter's slot, never its value, so a read
// whose contract reads a field of an owned name stops. It's judged by name alone, never by reach, since road
// B's reads are keyed by type, not by what reaches them.
func (lowering *lowering) refuseOverloadGuardedGetters(owned map[string]bool) error {
	for _, read := range lowering.overloadGuardedFullReads {
		if name := overloadGuardedContractReads(
			lowering.result,
			read.contract,
			owned,
			map[ir.ViewContractID]bool{},
		); name != "" {
			return lowering.notYet(read.node, overloadGuardedReadWords+
				"at "+
				read.element+
				", whose full contract reads "+
				name+
				", a name an accessor in the program holds")
		}
	}
	return nil
}

// overloadGuardedContractReads is the first field contract id's graph reads whose name owned holds, or "".
//
// Mutates: seen is the walk's set of contracts already asked, shared with every call it makes so a recursive
// contract is asked once.
func overloadGuardedContractReads(
	program *ir.Program,
	id ir.ViewContractID,
	owned map[string]bool,
	seen map[ir.ViewContractID]bool,
) string {
	if id <= 0 || int(id) > len(program.ViewContracts) || seen[id] {
		return ""
	}
	seen[id] = true
	contract := program.ViewContracts[id-1]
	for _, field := range contract.Fields {
		if owned[field.Name] {
			return field.Name
		}
		if name := overloadGuardedContractReads(program, field.Contract, owned, seen); name != "" {
			return name
		}
	}
	for _, member := range contract.Members {
		if name := overloadGuardedContractReads(program, member, owned, seen); name != "" {
			return name
		}
	}
	return ""
}

// overloadGuardedEscape is NotYet at node when receiver's elements are keyed and member hands them to program
// code with no read of their own: sort's and toSorted's comparator, flatMap's callback, and a Set built from
// the array, whose own reads aren't an array's.
func (lowering *lowering) overloadGuardedEscape(node, receiver *ast.Node, member string) error {
	if len(lowering.overloadGuardedReadKeyOf().claims) == 0 {
		return nil
	}
	target := lowering.checker.GetNonNullableType(lowering.concrete(lowering.checker.GetTypeAtLocation(receiver)))
	element, mixed := lowering.overloadGuardedReadElement(target)
	if !mixed && (element == nil || !lowering.overloadGuardedKeyed(lowering.concrete(element))) {
		return nil
	}
	return lowering.notYet(node, overloadGuardedReadWords+"handed out through "+member+" (not checked yet)")
}

// overloadGuardedReadsServe is whether the certificate's call node, whose claim is target, is served by its
// reads: target's contract is membership-only, so every keyed read checks it, and the key holds target. A
// claim the key never saw, which a key collected from every call can't miss, stops rather than go unread.
func (lowering *lowering) overloadGuardedReadsServe(node *ast.Node, target *checker.Type) (bool, error) {
	id, viewContractError := lowering.viewContract(node, target)
	if viewContractError != nil {
		var notYet *NotYet
		var refused *Refused
		if errors.As(viewContractError, &notYet) || errors.As(viewContractError, &refused) {
			return false, nil
		}
		return false, viewContractError
	}
	if !elementContractCheckable(lowering.result, id, map[ir.ViewContractID]bool{}) ||
		!overloadGuardedMembershipOnly(lowering.result, id, map[ir.ViewContractID]bool{}) {
		return false, nil
	}
	for _, claim := range lowering.overloadGuardedReadKeyOf().claims {
		if claim.target == nil || claim.target == target {
			return true, nil
		}
	}
	return false, lowering.notYet(node, overloadGuardedArrayWords+"whose element type the read key never saw")
}

// overloadGuardedMembershipOnly is whether contract id's runtime match (view_unions_untagged.c's
// adamic_view_untagged_plain_matches) reads only a representation or a kind field: a scalar, compared by its
// representation, which is typeof; undefined; an object with a required scalar kind field, which the match
// reads alone as the open kind selector, a tag compare for a literal kind, as predicateMembership's; or a union
// of those. An object held as a union, which the match reads as any nonprimitive, a fixed tuple, an
// intersection, a class's statics or a contract of any other kind answers false.
//
// Mutates: seen is the walk's set of contracts already asked, shared with every call it makes so a recursive
// contract is asked once.
func overloadGuardedMembershipOnly(program *ir.Program, id ir.ViewContractID, seen map[ir.ViewContractID]bool) bool {
	if id <= 0 || int(id) > len(program.ViewContracts) || seen[id] {
		return false
	}
	seen[id] = true
	contract := program.ViewContracts[id-1]
	if contract.Unsupported != "" || contract.Intersection {
		return false
	}
	switch contract.Kind {
	case ir.ViewScalar, ir.ViewUndefined:
		return true
	case ir.ViewObject:
		if contract.Of == ir.Union || contract.FixedTuple || contract.NominalClass != 0 {
			return false
		}
		for _, field := range contract.Fields {
			if field.Name != "kind" ||
				field.Optional ||
				field.Contract <= 0 ||
				int(field.Contract) > len(program.ViewContracts) {
				continue
			}
			child := program.ViewContracts[field.Contract-1]
			return child.Kind == ir.ViewScalar &&
				(child.Of == ir.Number || child.Of == ir.Boolean || child.Of == ir.String)
		}
		return false
	case ir.ViewUnion:
		if len(contract.Members) == 0 {
			return false
		}
		for _, member := range contract.Members {
			if !overloadGuardedMembershipOnly(program, member, seen) {
				return false
			}
		}
		return true
	}
	return false
}
