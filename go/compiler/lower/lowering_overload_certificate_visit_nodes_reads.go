package lower

import (
	"errors"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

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
	if !elementContractCheckable(lowering.result, id, map[ir.ViewContractId]bool{}) {
		return nil, lowering.notYet(
			node,
			overloadGuardedReadWords+"at "+lowering.checker.TypeToString(element)+", whose contract can't be checked",
		)
	}
	if !overloadGuardedMembershipOnly(lowering.result, id, map[ir.ViewContractId]bool{}) {
		if accessor := lowering.overloadGuardedAccessor(id); accessor != "" {
			return nil, lowering.notYet(node, overloadGuardedReadWords+
				"at "+
				lowering.checker.TypeToString(element)+
				", whose full contract reads an accessor, "+
				accessor)
		}
		if fieldless := overloadGuardedFieldless(lowering.result, id, map[ir.ViewContractId]bool{}); fieldless != "" {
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
	id ir.ViewContractId,
) (ir.ViewContractId, error) {
	if element.Flags()&checker.TypeFlagsUnion == 0 ||
		id <= 0 ||
		int(id) > len(lowering.result.ViewContracts) ||
		lowering.result.ViewContracts[id-1].Kind != ir.ViewUnion {
		return id, nil
	}
	types := map[ir.ViewContractId][]*checker.Type{}
	for typeId, contract := range lowering.result.ViewContractTypes {
		if target := lowering.viewContractTargets[typeId]; target != nil {
			types[contract] = append(types[contract], target)
		}
	}
	union := lowering.result.ViewContracts[id-1]
	var kept []ir.ViewContractId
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
	return ir.ViewContractId(len(lowering.result.ViewContracts)), nil
}

// overloadGuardedAccessor names the first accessor a type of contract id's graph declares, Type.name, or ""
// when none does: a field the contract reads that is an accessor, or a getter on a class's prototype, either
// of which a whole-contract check could run. The graph is the contract, its fields' contracts and its union
// members', each mapped back to the types viewContract built it for.
func (lowering *lowering) overloadGuardedAccessor(id ir.ViewContractId) string {
	types := map[ir.ViewContractId][]int{}
	for typeId, contract := range lowering.result.ViewContractTypes {
		types[contract] = append(types[contract], typeId)
	}
	seen := map[ir.ViewContractId]bool{}
	var walk func(id ir.ViewContractId) string
	walk = func(id ir.ViewContractId) string {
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
				if property.Flags()&(ast.SymbolFlagsGetAccessor|ast.SymbolFlagsSetAccessor) != 0 {
					return lowering.checker.TypeToString(target) + "." + property.Name()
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
			map[ir.ViewContractId]bool{},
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
	if !elementContractCheckable(lowering.result, id, map[ir.ViewContractId]bool{}) ||
		!overloadGuardedMembershipOnly(lowering.result, id, map[ir.ViewContractId]bool{}) {
		return false, nil
	}
	for _, claim := range lowering.overloadGuardedReadKeyOf().claims {
		if claim.target == nil || claim.target == target {
			return true, nil
		}
	}
	return false, lowering.notYet(node, overloadGuardedArrayWords+"whose element type the read key never saw")
}
