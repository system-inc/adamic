package lower

import (
	"fmt"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// UntaggedViewMember retains the selected contract for later checked reads.
// Tags only filter candidates. A successful tag never certifies other fields.
type UntaggedViewMember struct {
	Contract ir.ViewContractId
	Tags     []UntaggedViewTag
}

type UntaggedViewTag struct {
	Field   string
	Allowed []ir.ViewLiteral
}

// UntaggedViewMembers plans an already interned object union at a read. It does
// not admit casts or certify a deferred member. Shared dispatch owns those jobs.
func UntaggedViewMembers(contracts []ir.ViewContract, union ir.ViewContractId) ([]UntaggedViewMember, error) {
	lookup := func(id ir.ViewContractId) (ir.ViewContract, error) {
		if id <= 0 || int(id) > len(contracts) {
			return ir.ViewContract{}, fmt.Errorf("unavailable checked-view contract %d", id)
		}
		return contracts[int(id)-1], nil
	}
	root, lookupError := lookup(union)
	if lookupError != nil {
		return nil, lookupError
	}
	if root.Kind != ir.ViewUnion || len(root.Members) == 0 {
		return nil, fmt.Errorf("%s is not a nonempty object union", root.Name)
	}
	members := make([]UntaggedViewMember, 0, len(root.Members))
	for _, id := range root.Members {
		contract, lookupError := lookup(id)
		if lookupError != nil {
			return nil, lookupError
		}
		if contract.Kind != ir.ViewObject || contract.Of != ir.Object {
			return nil, fmt.Errorf("union member %s needs its owning family adapter", contract.Name)
		}
		member := UntaggedViewMember{Contract: id}
		for _, field := range contract.Fields {
			// An absent optional tag is legal, so it cannot exclude this candidate.
			if field.Optional {
				continue
			}
			tag, lookupError := lookup(field.Contract)
			if lookupError != nil {
				return nil, lookupError
			}
			if tag.Kind != ir.ViewScalar || len(tag.Allowed) == 0 {
				continue
			}
			for _, literal := range tag.Allowed {
				if literal.Of != ir.Number && literal.Of != ir.String && literal.Of != ir.Boolean {
					return nil, fmt.Errorf("unsupported tag contract %s.%s", contract.Name, field.Name)
				}
			}
			member.Tags = append(
				member.Tags,
				UntaggedViewTag{Field: field.Name, Allowed: append([]ir.ViewLiteral(nil), tag.Allowed...)},
			)
		}
		members = append(members, member)
	}
	return members, nil
}

// Contract construction and completion use this to mark supported union reads. Tagged
// members defer unread descendants. Field-only membership needs a complete,
// recursive plain-data contract; unavailable adapters remain named obligations.
func (lowering *lowering) supportsUntaggedRead(root ir.ViewContract) bool {
	seen := map[ir.ViewContractId]bool{}
	var supported func(ir.ViewContractId) bool
	supported = func(id ir.ViewContractId) bool {
		if id <= 0 || int(id) > len(lowering.result.ViewContracts) {
			return false
		}
		contract := lowering.result.ViewContracts[id-1]
		if (contract.Unsupported != "" && contract.Unsupported != "untagged object union") || contract.Nominal != "" {
			return false
		}
		if contract.Kind == ir.ViewScalar {
			return contract.Of == ir.Number ||
				contract.Of == ir.String ||
				contract.Of == ir.Boolean ||
				contract.Of == ir.MaybeNumber ||
				contract.Of == ir.MaybeBoolean
		}
		if contract.Kind == ir.ViewCallable {
			return contract.Result != 0 || contract.DiscardResult
		}
		if contract.Kind == ir.ViewUndefined {
			return true
		}
		if seen[id] {
			return true
		}
		seen[id] = true
		defer delete(seen, id)
		if contract.Kind == ir.ViewArray {
			return supported(contract.Element)
		}
		if contract.Kind == ir.ViewUnion {
			if len(contract.Members) == 0 {
				return false
			}
			for _, member := range contract.Members {
				if !supported(member) {
					return false
				}
			}
			return true
		}
		if contract.Kind != ir.ViewObject {
			return false
		}
		tagged := false
		for _, field := range contract.Fields {
			if field.Optional || field.Contract <= 0 || int(field.Contract) > len(lowering.result.ViewContracts) {
				continue
			}
			child := lowering.result.ViewContracts[field.Contract-1]
			tagged = tagged || child.Kind == ir.ViewScalar && (len(child.Allowed) != 0 ||
				field.Name == "kind" && (child.Of == ir.Number || child.Of == ir.String || child.Of == ir.Boolean))
		}
		if tagged {
			return true
		}
		for _, field := range contract.Fields {
			if !supported(field.Contract) {
				return false
			}
		}
		return true
	}
	if root.Kind != ir.ViewUnion || root.Of != ir.Object || len(root.Members) == 0 {
		return false
	}
	for _, id := range root.Members {
		if !supported(id) {
			return false
		}
	}
	return true
}

// untaggedArrayElement joins only array members' logical element contracts.
// It never chooses an arbitrary member's physical representation.
func (lowering *lowering) untaggedArrayElement(target *checker.Type) *checker.Type {
	if element := lowering.viewArrayElementType(target); element != nil {
		return element
	}
	if target.Flags()&checker.TypeFlagsUnion == 0 {
		return nil
	}
	var elements []*checker.Type
	for _, member := range target.Types() {
		element := lowering.viewArrayElementType(member)
		if element == nil {
			return nil
		}
		elements = append(elements, element)
	}
	if len(elements) == 0 {
		return nil
	}
	return lowering.checker.GetUnionType(elements)
}

func (lowering *lowering) completeUntaggedRecursiveContracts() {
	// Optional array descriptors may be copied while their element is reserved.
	// Only a completed canonical descriptor can supply the missing element.
	for index, contract := range lowering.result.ViewContracts {
		if contract.Kind == ir.ViewArray && contract.Element == 0 && contract.ObjectPresent > 0 {
			canonical := lowering.result.ViewContracts[contract.ObjectPresent-1]
			if canonical.Kind == ir.ViewArray && canonical.Element > 0 {
				lowering.result.ViewContracts[index].Element = canonical.Element
			}
		}
	}

	for index, contract := range lowering.result.ViewContracts {
		if contract.Unsupported == "untagged object union" && lowering.supportsUntaggedRead(contract) {
			lowering.result.ViewContracts[index].Unsupported = ""
		}
	}
}

// Callable union membership uses each producer-certified member signature;
// the checker's synthesized union signature is not an implementation contract.
func (lowering *lowering) prepareUntaggedCallableUnionRead(
	node *ast.Node,
	target *checker.Type,
) (ir.ViewContractId, error) {
	id := lowering.result.ViewContractTypes[int(target.Id())]
	if id == 0 {
		id = ir.ViewContractId(len(lowering.result.ViewContracts) + 1)
		lowering.result.ViewContracts = append(lowering.result.ViewContracts, ir.ViewContract{})
		lowering.result.ViewContractTypes[int(target.Id())] = id
	}
	contract := ir.ViewContract{Kind: ir.ViewUnion, Of: ir.Closure, Name: lowering.checker.TypeToString(target)}
	for _, member := range target.Types() {
		if !lowering.callableViewContract(member) {
			return 0, lowering.notYet(node, "a callable union member without a producer signature")
		}
		child, prepareUntaggedCallableMemberError := lowering.prepareUntaggedCallableMember(node, member)
		if prepareUntaggedCallableMemberError != nil {
			return 0, prepareUntaggedCallableMemberError
		}
		if lowering.untaggedCallableTargets == nil {
			lowering.untaggedCallableTargets = map[ir.ViewContractId]*checker.Type{}
		}
		lowering.untaggedCallableTargets[child] = member
		lowering.result.ViewContracts[child-1].Unsupported = ""
		contract.Members = append(contract.Members, child)
	}
	lowering.result.ViewContracts[id-1] = contract
	return id, nil
}

// untaggedStructuralWalk is prepareUntaggedStructuralRead's state across one walk: the types it has
// seen, and how deep a growing generic is open on its path (typeNesting).
type untaggedStructuralWalk struct {
	seen    map[*checker.Type]bool
	nesting typeNesting
}

// Prepare nested callable obligations using lane 5's existing descriptor builder.
// Only represented fixed scalar signatures are certified; errors stay lazy. A type this walk can't see
// to the end of, a generic that deepens itself (#k031ey0), is left unprepared, so a callable member
// past it stays Unsupported and its read stops.
func (lowering *lowering) prepareUntaggedStructuralRead(
	node *ast.Node,
	target *checker.Type,
	walk *untaggedStructuralWalk,
) {
	if target == nil || walk.seen[target] {
		return
	}
	walk.seen[target] = true
	ok, leave := walk.nesting.enter(target)
	defer leave()
	if !ok {
		return
	}
	if lowering.callableViewContract(target) {
		if lowering.untaggedCallableShape(target) {
			if id, prepareUntaggedCallableMemberError := lowering.prepareUntaggedCallableMember(
				node,
				target,
			); prepareUntaggedCallableMemberError == nil {
				lowering.result.ViewContracts[id-1].Unsupported = ""
			}
		}
		return
	}
	if target.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range target.Types() {
			lowering.prepareUntaggedStructuralRead(node, member, walk)
		}
		return
	}
	if element := lowering.untaggedArrayElement(target); element != nil {
		lowering.prepareUntaggedStructuralRead(node, element, walk)
		return
	}
	if target.Flags()&checker.TypeFlagsObject == 0 {
		return
	}
	for _, field := range lowering.checker.GetPropertiesOfType(target) {
		lowering.prepareUntaggedStructuralRead(node, lowering.checker.GetTypeOfSymbol(field), walk)
	}
}

// Reuse closureRecords' checker proof and the code-identity registry.
// Assignability is sufficient only when the scalar calling convention agrees.
func (lowering *lowering) certifyUntaggedCallableProducers() {
	for id, target := range lowering.untaggedCallableTargets {
		contract := &lowering.result.ViewContracts[id-1]
		contract.ProducerCertified = true
		contract.Functions = nil
		for _, producer := range lowering.closureRecords {
			function := lowering.result.Functions[producer.function]
			// Named functions also have a direct-call record. Only their closure
			// thunk has the code convention registered by the callable adapter.
			if !function.Closure || function.Receiver {
				continue
			}
			if lowering.checker.IsTypeAssignableTo(producer.proven, target) &&
				lowering.untaggedCallableAbi(producer.function, *contract) &&
				lowering.uniquelyAssignableCallable(producer.proven, id) {
				contract.Functions = append(contract.Functions, producer.function)
			}
		}
	}
}
func certifiedUntaggedCallableRead(program *ir.Program, id ir.ViewContractId) bool {
	if id <= 0 || int(id) > len(program.ViewContracts) {
		return false
	}
	contract := program.ViewContracts[id-1]
	if contract.Unsupported != "" {
		return false
	}
	if contract.Kind == ir.ViewCallable {
		return contract.ProducerCertified
	}
	if contract.Kind != ir.ViewUnion || contract.Of != ir.Closure || len(contract.Members) == 0 {
		return false
	}
	for _, member := range contract.Members {
		if !certifiedUntaggedCallableRead(program, member) {
			return false
		}
	}
	return true
}
