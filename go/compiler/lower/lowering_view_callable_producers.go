package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// Checker assignability does not adapt packed native arguments. Membership
// certification is sound only if the implementation and view use the same calling convention.
func (lowering *lowering) untaggedCallableAbi(index int, contract ir.ViewContract) bool {
	function := lowering.result.Functions[index]
	if !function.Closure ||
		function.Receiver ||
		function.RestElement != 0 ||
		len(function.Parameters) != len(contract.Parameters) {
		return false
	}
	// The producer registry records only fixed scalar or void results. A
	// discarded result still needs a recorded implementation signature.
	if function.Returns != 0 &&
		function.Returns != ir.Number &&
		function.Returns != ir.Boolean &&
		function.Returns != ir.String {
		return false
	}
	for index, local := range function.Parameters {
		of := lowering.result.ViewContracts[contract.Parameters[index]-1].Of
		if of == 0 || lowering.result.Locals[local].Type != of {
			return false
		}
	}
	return contract.DiscardResult ||
		contract.Result != 0 && function.Returns == lowering.result.ViewContracts[contract.Result-1].Of
}

// Use the allocation graph's joins and projections to find known implementations.
// Unknown frontiers retain the existing runtime checks and are never certificates.
func reachingCallableProducers(graph *allocationFlowGraph, expression ir.Expression) []int {
	producers := []int{}
	seenFunctions, seenNodes := map[int]bool{}, map[int]bool{}
	var follow func(ir.Expression, int)
	demand := func(node int) {
		// Every record's values are one node (recordValuesNode), so a closure any record holds isn't a
		// producer of this read's: a record entry's read stays the unknown frontier it was before the node.
		if seenNodes[node] || node == graph.recordValuesNode() {
			return
		}
		seenNodes[node] = true
		for _, source := range graph.sources[node] {
			follow(source, 0)
		}
	}
	follow = func(value ir.Expression, depth int) {
		if value == nil || depth >= 32 {
			return
		}
		if closure, ok := value.(ir.MakeClosure); ok {
			if !seenFunctions[closure.Function] {
				seenFunctions[closure.Function] = true
				producers = append(producers, closure.Function)
			}
			return
		}
		if sources, _, recognized := graph.projectedSources(value, depth); recognized {
			for _, source := range sources {
				follow(source, depth+1)
			}
			return
		}
		switch wrapper := value.(type) {
		case ir.Conditional:
			follow(wrapper.WhenTrue, depth+1)
			follow(wrapper.WhenNot, depth+1)
			return
		case ir.Box:
			follow(wrapper.Value, depth+1)
			return
		case ir.Narrow:
			follow(wrapper.Value, depth+1)
			return
		case ir.Unwrap:
			follow(wrapper.Value, depth+1)
			return
		case ir.CheckedCast:
			follow(wrapper.Value, depth+1)
			return
		default:
			// Every other value is no wrapper, so the graph follows it as itself below.
		}
		graph.follow(value, func(int) {
			// An allocation the graph meets is no closure, so it produces nothing a call could reach.
		}, demand, func(string) {
			// An unknown frontier is no producer: the read keeps its runtime check there.
		})
	}
	follow(expression, 0)
	return producers
}

// A known assignable producer with an incompatible calling convention is valid TypeScript but
// cannot satisfy this adapter. Diagnose that at the demanded read, before C or JS.
func (lowering *lowering) callableProducerViewRefusal(graph *allocationFlowGraph, read ir.Property) error {
	root := lowering.result.ViewContractTypes[read.ViewTypeId]
	if root == 0 {
		return nil
	}
	contract := lowering.result.ViewContracts[root-1]
	if contract.Kind != ir.ViewCallable && contract.Kind != ir.ViewUnion {
		return nil
	}
	active := map[ir.ViewContractId]bool{}
	var inspect func(ir.ViewContractId, ir.Expression) error
	inspect = func(id ir.ViewContractId, value ir.Expression) error {
		if id == 0 || active[id] {
			return nil
		}
		active[id] = true
		defer delete(active, id)
		contract := lowering.result.ViewContracts[id-1]
		if contract.Kind == ir.ViewCallable || contract.Kind == ir.ViewUnion && contract.Of == ir.Closure {
			members := contract.Members
			if contract.Kind == ir.ViewCallable {
				members = []ir.ViewContractId{id}
			}
			for _, function := range reachingCallableProducers(graph, value) {
				assignableMembers, exactMembers, compatible, known :=
					map[ir.ViewContractId]bool{}, map[ir.ViewContractId]bool{}, false, false
				for _, producer := range lowering.closureRecords {
					if producer.function != function {
						continue
					}
					known = true
					for _, member := range members {
						target := lowering.untaggedCallableTargets[member]
						if target != nil && lowering.checker.IsTypeAssignableTo(producer.proven, target) {
							assignableMembers[member] = true
							if checker.CheckerIsTypeIdenticalTo(lowering.checker, producer.proven, target) {
								exactMembers[member] = true
							}
							compatible = compatible ||
								lowering.untaggedCallableAbi(function, lowering.result.ViewContracts[member-1])
						}
					}
				}
				// A known producer that fits no member is a cast the checker was told to believe. Base refused the read
				// as an unsupported representation conversion, and so does this, rather than compile a read that only
				// fails at run time where Node succeeds (bad_callable.a, ruling (b) on #aecx10a).
				if known && len(assignableMembers) == 0 && lowering.allCallableTargets(members) {
					return &Refused{
						Where: read.ViewWhere,
						What: "checked view read of field " +
							read.Name +
							" with unsupported representation conversion contract",
						Fix: "prove or implement the representation conversion contract before reading this field",
					}
				}
				if len(assignableMembers) > 1 {
					// A producer identical to one member is carried by that member, the
					// representation that needs no adaptation. Otherwise nothing selects one.
					if len(exactMembers) != 1 {
						return &Refused{
							Where: read.ViewWhere,
							What:  "a checked callable producer assignable to more than one union member",
							Fix:   "wrap the producer in an arrow with parameters and result that select exactly one view member",
						}
					}
					for member := range exactMembers {
						compatible = lowering.untaggedCallableAbi(function, lowering.result.ViewContracts[member-1])
					}
				}
				if len(assignableMembers) != 0 && !compatible {
					return &NotYet{
						Where: read.ViewWhere,
						What:  "a checked callable producer with a different scalar storage, arity, or receiver convention; wrap the producer in an arrow with the view member's exact parameters and result",
					}
				}
			}
			return nil
		}
		// Tagged object membership checks only its selectors. Unread callable
		// descendants remain deferred until their own checked field read.
		if contract.Kind == ir.ViewObject {
			for _, field := range contract.Fields {
				child := lowering.result.ViewContracts[field.Contract-1]
				if !field.Optional && child.Kind == ir.ViewScalar && (len(child.Allowed) != 0 || field.Name == "kind" &&
					(child.Of == ir.Number || child.Of == ir.Boolean || child.Of == ir.String)) {
					return nil
				}
			}
		}

		for _, member := range contract.Members {
			if inspectError := inspect(member, value); inspectError != nil {
				return inspectError
			}
		}
		for _, field := range contract.Fields {
			child := lowering.result.ViewContracts[field.Contract-1]
			projected := ir.Property{Object: value, Name: field.Name, Of: child.Of}
			if inspectError := inspect(field.Contract, projected); inspectError != nil {
				return inspectError
			}
		}
		return nil
	}
	return inspect(root, read)
}

// A certificate cannot choose between multiple logically assignable union arms,
// unless the producer's type is identical to exactly one of them, which carries it.
// Shared member contracts stay conservative if any containing union is ambiguous.
func (lowering *lowering) uniquelyAssignableCallable(producer *checker.Type, member ir.ViewContractId) bool {
	for _, union := range lowering.result.ViewContracts {
		if union.Kind != ir.ViewUnion || union.Of != ir.Closure {
			continue
		}
		contains := false
		for _, child := range union.Members {
			contains = contains || child == member
		}
		if !contains {
			continue
		}
		matches, exacts, exact := 0, 0, ir.ViewContractId(0)
		for _, child := range union.Members {
			if target := lowering.untaggedCallableTargets[child]; target != nil &&
				lowering.checker.IsTypeAssignableTo(producer, target) {
				matches++
				if checker.CheckerIsTypeIdenticalTo(lowering.checker, producer, target) {
					exacts, exact = exacts+1, child
				}
			}
		}
		if exacts == 1 {
			if exact != member {
				return false
			}
			continue
		}
		if matches != 1 {
			return false
		}
	}
	return true
}

// allCallableTargets says whether every member names its checker callable target, so assignability to none of them
// is a proof that the producer fits none and not a member the lowering never recorded.
func (lowering *lowering) allCallableTargets(members []ir.ViewContractId) bool {
	for _, member := range members {
		if lowering.untaggedCallableTargets[member] == nil {
			return false
		}
	}
	return true
}
