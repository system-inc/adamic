// Verification of single static assignment form: the property, checked rather than asserted.
//
// `Construct` is only useful if what it produces is actually SSA, and "the tests pass" is weak
// evidence when the tests were written by the same person as the construction. So the defining
// property is checked directly, over whatever function is handed in:
//
//  1. Every value is defined at most once.
//  2. Every use is dominated by its definition.
//
// The second is the real one. It is what makes SSA worth having: a pass that sees a use can reach
// the single definition and know it has already executed. A construction that places a phi at the
// wrong block, or renames a use to a definition sitting on a sibling branch, breaks exactly this
// and breaks nothing that a structural well-formedness check would notice.
//
// # Phi operands are checked against the predecessor, not the phi's own block
//
// A phi is not an ordinary instruction. Its operand for predecessor P is read on the edge from P,
// so the definition must dominate P's exit, not the block holding the phi. Checking it the naive
// way reports a false failure on every correct loop phi, since the back edge's value is defined
// below the header. This distinction is the single easiest thing to get wrong in a checker of this
// kind, and getting it wrong produces a checker that rejects correct code, which is at least loud.
// The reverse mistake - checking phis as though they were instructions in the predecessor - is the
// dangerous one, and it is why this is spelled out.
//
// # Dominance is computed here, over this graph
//
// The Cooper-Harvey-Kennedy fixed point is run here over `Function.Blocks`. It is twenty lines
// because reverse postorder is already established, and being a second implementation is
// acceptable for a checker: a checker that shares an implementation with the thing it checks can
// agree with it and both be wrong.
//
// Lifted from cohere's ssa_verify.go (high_level_intermediate_representation at 715ba94). Adamic:
// no definition here is a context store, so every one is recorded; and a definition by an
// instruction that may throw is placed at the top of the block it goes on to, since the edge to
// its handler leaves before the definition is made.
package flow

import "fmt"

// SSAViolation is one broken invariant.
type SSAViolation struct {
	// Kind is which invariant broke.
	Kind SSAViolationKind
	// Identifier is the value involved.
	Identifier IdentifierId
	// Block is where the violating use or duplicate definition sits.
	Block BlockId
	// Detail is a human-readable explanation naming both ends.
	Detail string
}

func (violation SSAViolation) String() string { return violation.Detail }

// SSAViolationKind is which of the two invariants a violation breaks.
type SSAViolationKind uint8

const (
	// SSAViolationMultipleDefinitions is a value written more than once.
	SSAViolationMultipleDefinitions SSAViolationKind = iota
	// SSAViolationUseNotDominated is a use the definition does not dominate.
	SSAViolationUseNotDominated
)

// VerifySSA checks that a function is in single static assignment form and returns every violation.
//
// An empty result means the property holds. It does not mean the function was worth checking: a
// function whose variables are all globals or captured has almost nothing in the graph and
// passes trivially. `SSAStats` is how a caller tells a real pass from a vacuous one.
//
// Nested functions are not descended into; call it per function.
func VerifySSA(function *Function) []SSAViolation {
	if function == nil || len(function.Blocks) == 0 {
		return nil
	}

	var violations []SSAViolation
	dominance := computeDominance(function)

	// Where each value is defined. A parameter is defined at the entry block.
	definedIn := map[IdentifierId]BlockId{}
	// Position within the block, so a use earlier in the same block than its definition is caught.
	definedAt := map[IdentifierId]int{}

	recordDefinition := func(id IdentifierId, blockId BlockId, position int) {
		if previous, exists := definedIn[id]; exists {
			violations = append(violations, SSAViolation{
				Kind:       SSAViolationMultipleDefinitions,
				Identifier: id,
				Block:      blockId,
				Detail: fmt.Sprintf("value %s is defined in bb%d and again in bb%d",
					function.PlaceString(Place{Identifier: id}), previous, blockId),
			})
			return
		}
		definedIn[id] = blockId
		definedAt[id] = position
	}

	for index := range function.Params {
		recordDefinition(function.Params[index].Identifier, function.Entry, -1)
	}

	for _, block := range function.Blocks {
		// A phi's result is defined at the top of its block, before every instruction.
		for _, phi := range block.Phis {
			recordDefinition(phi.Place.Identifier, block.Id, -1)
		}
		throws, endsInThrow := block.Terminal.(*MayThrow)
		for position, instructionId := range block.Instructions {
			instruction := function.Instructions[instructionId]
			EachInstructionPlace(instruction, func(place Place, role PlaceRole) {
				if role != PlaceRoleDefine {
					return
				}
				// A throwing instruction's definition is made only if it doesn't throw, so it holds
				// from the top of the block control goes on to, never on the edge to the handler. A
				// handler use naming it is a value the throw never made, and this is where it shows.
				if endsInThrow && position == len(block.Instructions)-1 {
					recordDefinition(place.Identifier, throws.Next, -1)
					return
				}
				recordDefinition(place.Identifier, block.Id, position)
			})
		}
		EachTerminalPlace(block.Terminal, func(place Place, role PlaceRole) {
			if role == PlaceRoleDefine {
				recordDefinition(place.Identifier, block.Id, len(block.Instructions))
			}
		})
	}

	// checkUse verifies one use sitting in useBlock at usePosition.
	checkUse := func(id IdentifierId, useBlock BlockId, usePosition int, what string) {
		definitionBlock, defined := definedIn[id]
		if !defined {
			// Never defined in this function: a global, an import, or a capture. Not a violation;
			// SSA says nothing about values this function does not define.
			return
		}
		if definitionBlock == useBlock {
			if definedAt[id] > usePosition {
				violations = append(violations, SSAViolation{
					Kind:       SSAViolationUseNotDominated,
					Identifier: id,
					Block:      useBlock,
					Detail: fmt.Sprintf("%s in bb%d reads %s before it is defined in the same block",
						what, useBlock, function.PlaceString(Place{Identifier: id})),
				})
			}
			return
		}
		if !dominance.dominates(definitionBlock, useBlock) {
			violations = append(violations, SSAViolation{
				Kind:       SSAViolationUseNotDominated,
				Identifier: id,
				Block:      useBlock,
				Detail: fmt.Sprintf("%s in bb%d reads %s defined in bb%d, which does not dominate bb%d",
					what, useBlock, function.PlaceString(Place{Identifier: id}), definitionBlock, useBlock),
			})
		}
	}

	for _, block := range function.Blocks {
		// A phi operand is read on the edge from its predecessor, so it must be dominated by the
		// predecessor's exit rather than by the phi's own block. See the file comment.
		for _, phi := range block.Phis {
			for _, predecessorId := range PhiOperandsInOrder(phi) {
				operand := phi.Operands[predecessorId]
				predecessor, ok := function.Block(predecessorId)
				if !ok {
					continue
				}
				checkUse(operand.Identifier, predecessorId, len(predecessor.Instructions),
					fmt.Sprintf("phi operand for bb%d", predecessorId))
			}
		}
		for position, instructionId := range block.Instructions {
			instruction := function.Instructions[instructionId]
			EachInstructionPlace(instruction, func(place Place, role PlaceRole) {
				if role != PlaceRoleDefine {
					checkUse(place.Identifier, block.Id, position, "instruction")
				}
			})
		}
		EachTerminalPlace(block.Terminal, func(place Place, role PlaceRole) {
			if role != PlaceRoleDefine {
				checkUse(place.Identifier, block.Id, len(block.Instructions), "terminal")
			}
		})
	}

	return violations
}

// SSAStats counts what a verification actually had to look at.
//
// This exists because an empty violation list is exactly what a vacuous check returns. A function
// with no phis and no renamed values passes `VerifySSA` perfectly while proving nothing, and that
// is the failure mode this whole package has been bitten by twice. A caller reporting a clean run
// should report these numbers alongside it.
type SSAStats struct {
	// Phis is how many merge points were placed.
	Phis int
	// NamedValues is how many defined values carry a source name rather than being a temporary.
	// Zero here means no source variable was ever resolved, so nothing was renamed.
	NamedValues int
	// Uses is how many use sites were checked for dominance.
	Uses int
}

// CollectSSAStats measures one function.
func CollectSSAStats(function *Function) SSAStats {
	var stats SSAStats
	if function == nil {
		return stats
	}
	seen := map[IdentifierId]bool{}
	note := func(place Place) {
		if seen[place.Identifier] {
			return
		}
		seen[place.Identifier] = true
		if function.Identifiers[place.Identifier].Name != "" {
			stats.NamedValues++
		}
	}
	for _, block := range function.Blocks {
		stats.Phis += len(block.Phis)
		for _, phi := range block.Phis {
			note(phi.Place)
		}
		for _, instructionId := range block.Instructions {
			EachInstructionPlace(function.Instructions[instructionId], func(place Place, role PlaceRole) {
				if role == PlaceRoleDefine {
					note(place)
					return
				}
				stats.Uses++
			})
		}
		EachTerminalPlace(block.Terminal, func(place Place, role PlaceRole) {
			if role != PlaceRoleDefine {
				stats.Uses++
			}
		})
	}
	return stats
}

// dominanceTree is the immediate-dominator array over Function.Blocks, by position in that slice.
type dominanceTree struct {
	// position maps a block id to its index in Function.Blocks, which is reverse postorder.
	position map[BlockId]int
	// immediate[i] is the index of block i's immediate dominator; the entry is its own.
	immediate []int
}

// computeDominance runs Cooper-Harvey-Kennedy over the function's blocks.
//
// Function.Blocks is already in reverse postorder with unreachable blocks removed, which is the
// precondition the algorithm needs and the reason this is short.
func computeDominance(function *Function) *dominanceTree {
	tree := &dominanceTree{position: make(map[BlockId]int, len(function.Blocks))}
	for index, block := range function.Blocks {
		tree.position[block.Id] = index
	}
	tree.immediate = make([]int, len(function.Blocks))
	for index := range tree.immediate {
		tree.immediate[index] = -1
	}
	if len(function.Blocks) == 0 {
		return tree
	}
	tree.immediate[0] = 0

	intersect := func(left, right int) int {
		leftFinger := left
		rightFinger := right
		for leftFinger != rightFinger {
			for leftFinger > rightFinger {
				leftFinger = tree.immediate[leftFinger]
			}
			for rightFinger > leftFinger {
				rightFinger = tree.immediate[rightFinger]
			}
		}
		return leftFinger
	}

	for changed := true; changed; {
		changed = false
		for index := 1; index < len(function.Blocks); index++ {
			newImmediate := -1
			for _, predecessorId := range function.Blocks[index].Predecessors {
				predecessorIndex, ok := tree.position[predecessorId]
				if !ok || tree.immediate[predecessorIndex] == -1 {
					continue
				}
				if newImmediate == -1 {
					newImmediate = predecessorIndex
				} else {
					newImmediate = intersect(predecessorIndex, newImmediate)
				}
			}
			if newImmediate != -1 && tree.immediate[index] != newImmediate {
				tree.immediate[index] = newImmediate
				changed = true
			}
		}
	}
	return tree
}

// dominates reports whether every path from the entry to block passes through dominator.
//
// A block dominates itself, the standard convention.
func (tree *dominanceTree) dominates(dominator, block BlockId) bool {
	target, ok := tree.position[dominator]
	if !ok {
		return false
	}
	index, ok := tree.position[block]
	if !ok {
		return false
	}
	for {
		if index == target {
			return true
		}
		if index == 0 || tree.immediate[index] == -1 {
			return false
		}
		index = tree.immediate[index]
	}
}
