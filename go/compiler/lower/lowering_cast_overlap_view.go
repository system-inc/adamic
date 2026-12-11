package lower

import (
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// overlapViewCast lowers a cast from a represented union to one object type that only overlaps it (overlapTarget):
// a checked view of the target over the value's own runtime shape, whatever its tag and its layout, with no test at
// the cast. A value that holds the target's fields reads through it; one that doesn't stops at its first read, with
// the view's own located message. A write through the view is judged member by member, past the member-literal
// slots the view checks at each read (viewCastEnumSlots): where a member could be written something its own slot
// can't hold, the cast is NotYet, naming the member.
//
// No shape reaches that per-member loop today: main's view-site rule (a cast never launders a view its slot would
// refuse) judges the same widening at the cast first and refuses it, stricter than this NotYet. The loop stays as
// defense in depth if that rule ever narrows; TestUnionToInterfaceCastsStayRefused's "a member the view could write
// past" pins the shape as refused by that rule's own words, so a lift goes red there and points here (Adamic,
// #ha4hbqt).
func (lowering *lowering) overlapViewCast(
	node *ast.Node,
	value ir.Expression,
	source, target *checker.Type,
) (ir.Expression, error) {
	if value.Type() != ir.Object {
		return nil, lowering.notYet(
			node,
			"a checked view of "+lowering.checker.TypeToString(target)+" over a union held as other than an object",
		)
	}
	if len(lowering.checker.GetIndexInfosOfType(target)) != 0 {
		return nil, lowering.notYet(node, "a dictionary checked view")
	}
	slots := lowering.viewCastEnumSlots(node, source, target)
	for _, member := range castMembers(source) {
		if widening := lowering.widenedPast(member, target, slots, map[[2]*checker.Type]bool{}); widening != nil {
			return nil, lowering.notYet(node, "a checked view of "+
				lowering.checker.TypeToString(target)+
				" that could write "+
				lowering.checker.TypeToString(member)+
				" a field it can't hold")
		}
	}
	return lowering.view(node, value, source, target)
}

// viewCastRefusal judges a view cast castRefusal recorded (1900), an overlap or a structural view, as
// refuseWidening judges a downcast, the operand's type seen as the target, but past the member-literal slots
// the view checks at each read (viewCastEnumSlots), and then the slot the cast's own type goes into
// (castSlotRefusal). A cast with no such slot, and an upcast, which is no view cast, are refuseWidening's
// exactly, as they always were.
func (lowering *lowering) viewCastRefusal(node *ast.Node) error {
	if lowering.stringReadOnlyArgument(node) ||
		lowering.regexReplacementArgument(node) ||
		lowering.nodeFsFileReadOnlyArgument(node) ||
		lowering.regexCallbackIntrinsicView(node) {
		return nil
	}
	as := node.AsAsExpression()
	source, target := lowering.checker.GetTypeAtLocation(as.Expression), lowering.checker.GetTypeAtLocation(node)
	if lowering.checker.IsTypeAssignableTo(source, target) ||
		lowering.checker.IsTypeAssignableTo(lowering.checker.GetWidenedType(source), target) {
		return lowering.refuseWideningAt(node, true)
	}
	slots := lowering.viewCastEnumSlots(node, source, target)
	if slots == nil {
		return lowering.refuseWideningAt(node, true)
	}
	if found := lowering.widenedPast(source, target, slots, map[[2]*checker.Type]bool{}); found != nil {
		return lowering.wideningRefusal(node, source, target, found)
	}
	return lowering.castSlotRefusal(node)
}

// viewCastEnumSlots is the member-literal slots a view cast's target names that its view checks at each read
// (#snypn8c c6, Adamic's ruling under Adamic.md#casts.untagged-interface-view): present, and holding one of the slot's
// members, by the field's own contract, strictViewContract's scalar with the slot's literals allowed, which every read
// through a receiver of the holder's type is checked by. A check at the cast would be a snapshot a later write to the
// source could falsify, so the read is where it's made. widenedPast walks past exactly these, and judges every
// other slot as widened always has (Lower's seam: widened gets no mode, and no arm learns about views).
//
// The walk pairs the source's parts with the target's wherever widenedPast threads its past, and a slot is in
// only when every visit to it is one widened refuses for the enum alone: it's reached through readonly fields
// and readonly containers only, it's a finite set of one numeric enum's members (viewContractLiterals, so not a
// whole enum, a one-member enum or an enum object), and the source holds that enum's open value there. A visit
// through a writable field or a mutable container's element would let a write through the view store a value
// the read never checks, and a number, another enum's value or a non-member slot is refused as it always was;
// any one of those keeps the slot out wherever else it's met, since widenedPast names a slot by its holder type
// alone. The target's contract is built here, as view builds it, and a slot is then in on one of two arms. Its
// holder's contract, reached from the target's, checks it as a literal field. Or every visit to it crossed a
// field whose own contract isn't built (unbuiltFieldFamily): a demanded read of such a field is NotYet at
// compile time and its whole-value readers stay stopped (#rgrtt32), so no read or write through the view
// reaches the slot, and none can falsify it. That second arm is decided on the walk's own path, field by field
// from the target's contract, never by a holder's absence from a lookup: a contract registered under another
// type identity would read as absent, so a visit whose contract can't be followed fails closed (Lower, on
// #snypn8c). A slot on neither arm stays out, so a slot the view can't check fails closed.
func (lowering *lowering) viewCastEnumSlots(node *ast.Node, source, target *checker.Type) map[viewCastSlot]bool {
	walk := newViewCastSlotWalk()
	lowering.walkViewCastSlots(walk, source, target, viewCastPath{readonly: true})
	if len(walk.in) == 0 {
		return nil
	}
	root, viewContractError := lowering.viewContract(node, target)
	if viewContractError != nil {
		return nil
	}
	// The same walk again, now following the target's contract along each path, so each visit to a slot says
	// whether it crossed an unbuilt field. Its in and out are the first walk's, since neither reads a contract.
	walk = newViewCastSlotWalk()
	lowering.walkViewCastSlots(walk, source, target, viewCastPath{readonly: true, contract: root})
	reached := map[ir.ViewContractId]bool{}
	var reach func(ir.ViewContractId)
	reach = func(id ir.ViewContractId) {
		if id == 0 || reached[id] {
			return
		}
		reached[id] = true
		contract := lowering.result.ViewContracts[id-1]
		for _, field := range contract.Fields {
			reach(field.Contract)
		}
		for _, member := range contract.Members {
			reach(member)
		}
		reach(contract.Element)
	}
	reach(root)
	var slots map[viewCastSlot]bool
	for slot := range walk.in {
		if walk.out[slot] {
			continue
		}
		unreadable := walk.behind[slot] && !walk.exposed[slot]
		if !unreadable && !lowering.viewCastSlotChecked(slot, reached) {
			continue
		}
		if slots == nil {
			slots = map[viewCastSlot]bool{}
		}
		slots[slot] = true
	}
	return slots
}

// viewCastSlotWalk is what walkViewCastSlots has found: the slots each visit so far admits (in) and those some
// visit refuses (out), the slots some visit reached behind an unbuilt field (behind) and those some visit reached
// without crossing one (exposed), and the visits it has walked.
type viewCastSlotWalk struct {
	in, out         map[viewCastSlot]bool
	behind, exposed map[viewCastSlot]bool
	visited         map[viewCastVisit]bool
}

func newViewCastSlotWalk() *viewCastSlotWalk {
	return &viewCastSlotWalk{
		in:      map[viewCastSlot]bool{},
		out:     map[viewCastSlot]bool{},
		behind:  map[viewCastSlot]bool{},
		exposed: map[viewCastSlot]bool{},
		visited: map[viewCastVisit]bool{},
	}
}

// viewCastPath is what a visit carries from the root: whether every field and container on the way is one a
// write through the view can't reach (readonly), the target's contract for the visit's own target type where the
// walk could follow it field by field (contract, 0 where it couldn't), and whether the way crossed a field whose
// contract isn't built (behind), which nothing below it undoes.
type viewCastPath struct {
	readonly bool
	contract ir.ViewContractId
	behind   bool
}

// viewCastVisit is one pair walkViewCastSlots walks, with the path it's reached by.
type viewCastVisit struct {
	from, to *checker.Type
	path     viewCastPath
}

// walkViewCastSlots pairs from's parts with to's as widenedPast does where it threads its past: a union's
// members on either side, a type parameter's constraint, a container's elements and each field's value. It may
// walk more than widenedPast visits, never less, so every visit widenedPast walks past is one this classified.
// The contract is followed through fields alone; a union's member, a constraint or a container's element is
// walked with none, so behind is only ever set where a field's own contract says so.
func (lowering *lowering) walkViewCastSlots(walk *viewCastSlotWalk, from, to *checker.Type, path viewCastPath) {
	if lowering.sameUnionView(from, to) {
		return
	}
	definedFrom, definedTo := lowering.withoutUndefined(from), lowering.withoutUndefined(to)
	visit := viewCastVisit{from: definedFrom, to: definedTo, path: path}
	if definedFrom == definedTo || walk.visited[visit] || definedFrom.Flags()&checker.TypeFlagsNever != 0 {
		return
	}
	walk.visited[visit] = true
	unfollowed := viewCastPath{readonly: path.readonly, behind: path.behind}
	if definedFrom.Flags()&checker.TypeFlagsTypeParameter != 0 {
		if constraint := lowering.checker.GetBaseConstraintOfType(
			definedFrom,
		); constraint != nil && constraint != definedFrom {
			lowering.walkViewCastSlots(walk, constraint, definedTo, path)
		}
		return
	}
	if members := lowering.definedMembers(definedFrom); len(members) > 1 {
		for _, member := range members {
			lowering.walkViewCastSlots(walk, member, definedTo, path)
		}
		return
	}
	if members := lowering.definedMembers(definedTo); len(members) > 1 {
		// A member the value is assignable to is walked as widenedPast walks it, and one it isn't is the
		// member tsc's decomposition reaches, whose fields widenedPast judges one by one (openEnumTagDecomposed).
		for _, member := range members {
			if member.Flags()&checker.TypeFlagsPrimitive != 0 {
				continue
			}
			if lowering.checker.IsTypeAssignableTo(definedFrom, member) {
				lowering.walkViewCastSlots(walk, definedFrom, member, unfollowed)
			} else if lowering.structured(definedFrom) {
				lowering.walkViewCastFields(walk, definedFrom, member, unfollowed, false)
			}
		}
		return
	}
	if definedTo.Flags()&checker.TypeFlagsTypeParameter != 0 ||
		!lowering.structured(definedFrom) ||
		!lowering.structured(definedTo) {
		return
	}
	// A record's values and a function's parameters and results are judged by widened, not widenedPast, so
	// nothing under them is walked past.
	if lowering.recordElement(definedFrom) != nil && lowering.recordElement(definedTo) != nil {
		return
	}
	if len(lowering.checker.GetSignaturesOfType(definedFrom, checker.SignatureKindCall)) > 0 &&
		len(lowering.checker.GetSignaturesOfType(definedTo, checker.SignatureKindCall)) > 0 {
		return
	}
	fromContainers := lowering.containers(definedFrom)
	for _, viewed := range lowering.containers(definedTo) {
		for _, inside := range fromContainers {
			if !lowering.sameContainer(inside, viewed) {
				continue
			}
			through := viewCastPath{readonly: path.readonly && !lowering.mutableContainer(viewed), behind: path.behind}
			fromArguments, toArguments := lowering.checker.GetTypeArguments(
				inside,
			), lowering.checker.GetTypeArguments(viewed)
			for index, element := range fromArguments {
				// A tuple seen as an array: every element of it is seen as the array's element (widenedArguments).
				if checker.IsTupleType(inside) && !checker.IsTupleType(viewed) && len(toArguments) == 1 {
					lowering.walkViewCastSlots(walk, element, toArguments[0], through)
				} else if index < len(toArguments) {
					lowering.walkViewCastSlots(walk, element, toArguments[index], through)
				}
			}
			break
		}
	}
	if definedTo.Flags()&checker.TypeFlagsObject != 0 && len(lowering.containers(definedTo)) > 0 {
		return
	}
	lowering.walkViewCastFields(walk, definedFrom, definedTo, path, true)
}

// walkViewCastFields classifies each field of to that from holds, as widenedProperties visits it with to as the
// holder, and walks on into each one that isn't a member-literal slot when descend says widenedPast does. A
// method is judged by widened, never walked past. A field's contract is the one path.contract, to's, names for it;
// a field whose own contract is unbuilt sets behind for everything walked under it.
func (lowering *lowering) walkViewCastFields(
	walk *viewCastSlotWalk,
	from, to *checker.Type,
	path viewCastPath,
	descend bool,
) {
	for _, viewed := range lowering.checker.GetPropertiesOfType(to) {
		inside := lowering.checker.GetPropertyOfType(from, viewed.Name())
		if inside == nil || viewed.Flags()&ast.SymbolFlagsMethod != 0 || inside.Flags()&ast.SymbolFlagsMethod != 0 {
			continue
		}
		source, slot := lowering.checker.GetTypeOfSymbol(inside), lowering.checker.GetTypeOfSymbol(viewed)
		through := path.readonly && lowering.checker.IsReadonlySymbol(viewed)
		if lowering.viewCastMemberSlot(slot) {
			named := viewCastSlot{holder: to, field: viewed.Name()}
			switch {
			case through && lowering.viewCastOpenEnum(source, slot):
				walk.in[named] = true
			case !through ||
				!lowering.enumAssignable(source, slot) ||
				!lowering.checker.IsTypeAssignableTo(source, slot):
				// A visit widened would refuse for more than the enum, or one a write through the view reaches.
				walk.out[named] = true
			}
			if path.behind {
				walk.behind[named] = true
			} else {
				walk.exposed[named] = true
			}
			continue
		}
		if descend {
			field := viewCastPath{
				readonly: through,
				contract: lowering.viewCastFieldContract(path.contract, viewed.Name()),
				behind:   path.behind,
			}
			if field.contract != 0 &&
				strings.HasPrefix(lowering.result.ViewContracts[field.contract-1].Unsupported, unbuiltFieldFamily) {
				field.behind = true
			}
			lowering.walkViewCastSlots(walk, source, slot, field)
		}
	}
}

// viewCastFieldContract is the contract holder, an object contract, gives its field name, or 0 where holder is
// 0, isn't an object contract, or has no such field.
func (lowering *lowering) viewCastFieldContract(holder ir.ViewContractId, name string) ir.ViewContractId {
	if holder == 0 {
		return 0
	}
	contract := lowering.result.ViewContracts[holder-1]
	if contract.Kind != ir.ViewObject {
		return 0
	}
	for _, field := range contract.Fields {
		if field.Name == name {
			return field.Contract
		}
	}
	return 0
}

// viewCastMemberSlot is whether a field's type, less null and undefined, is a finite set of one numeric enum's
// members: what a view's contract checks a read against, and never a whole enum, which holds any number.
func (lowering *lowering) viewCastMemberSlot(slot *checker.Type) bool {
	present := lowering.checker.GetNonNullableType(slot)
	return lowering.numericEnum(lowering.enumIdentity(present)) && lowering.viewContractLiterals(present) != nil
}

// viewCastOpenEnum is whether source, a field's type in the source, is the open value of the slot's enum: the
// whole enum, or two or more of its members, the values the enum arms of widened refuse in a member slot.
func (lowering *lowering) viewCastOpenEnum(source, slot *checker.Type) bool {
	present := lowering.checker.GetNonNullableType(slot)
	if lowering.openNumericEnumType(source) {
		return lowering.enumIdentity(lowering.checker.GetNonNullableType(source)) == lowering.enumIdentity(present)
	}
	return lowering.openEnumTagDecomposed(source, present)
}

// viewCastSlotChecked is whether a contract reached from the view's checks the slot as a literal field: its
// holder's contract is an object one with the field, and the field's contract a scalar with literals allowed.
func (lowering *lowering) viewCastSlotChecked(slot viewCastSlot, reached map[ir.ViewContractId]bool) bool {
	id := lowering.result.ViewContractTypes[int(slot.holder.Id())]
	if id == 0 || !reached[id] {
		return false
	}
	holder := lowering.result.ViewContracts[id-1]
	if holder.Unsupported != "" || holder.Kind != ir.ViewObject {
		return false
	}
	for _, field := range holder.Fields {
		if field.Name != slot.field {
			continue
		}
		if field.Contract == 0 {
			return false
		}
		checked := lowering.result.ViewContracts[field.Contract-1]
		return checked.Unsupported == "" && checked.Kind == ir.ViewScalar && len(checked.Allowed) != 0
	}
	return false
}
