package flow

import ssa "github.com/system-inc/cohere/modules/static_single_assignment"

// cohereGraph adapts only graph maintenance. Static single assignment construction remains local
// until #5jxpf6r head 2; unused methods fail explicitly at that boundary.
type cohereGraph struct{}

var _ ssa.Graph[*Function, *BasicBlock, Place] = cohereGraph{}

func (cohereGraph) Entry(function *Function) ssa.BlockId { return ssa.BlockId(function.Entry) }
func (cohereGraph) BlockBound(function *Function) int {
	bound := int(function.nextBlock)
	for id := range function.blocksById {
		if int(id) >= bound {
			bound = int(id) + 1
		}
	}
	return bound
}
func (cohereGraph) Block(function *Function, id ssa.BlockId) (*BasicBlock, bool) {
	return function.Block(BlockId(id))
}
func (cohereGraph) Blocks(function *Function) []*BasicBlock { return function.Blocks }

// SetBlocks puts function's blocks in the order ReversePostorder found.
//
// Mutates: function is the graph ssa.Graph's setter writes back to, which is how cohere's reverse postorder hands
// its order to the function it read.
func (cohereGraph) SetBlocks(function *Function, blocks []*BasicBlock) {
	function.Blocks = blocks
}

func (cohereGraph) Retain(function *Function, keep func(id ssa.BlockId) bool) {
	for id := range function.blocksById {
		if !keep(ssa.BlockId(id)) {
			delete(function.blocksById, id)
		}
	}
}
func (cohereGraph) Id(block *BasicBlock) ssa.BlockId { return ssa.BlockId(block.Id) }
func (cohereGraph) Predecessors(block *BasicBlock) []ssa.BlockId {
	predecessors := make([]ssa.BlockId, len(block.Predecessors))
	for index, id := range block.Predecessors {
		predecessors[index] = ssa.BlockId(id)
	}
	return predecessors
}

// SetPredecessors gives block the predecessors MarkPredecessors found, reusing its slice.
//
// Mutates: block is the block ssa.Graph's setter writes back to, which is how cohere's MarkPredecessors hands the
// predecessors it found to the block it read.
func (cohereGraph) SetPredecessors(block *BasicBlock, predecessors []ssa.BlockId) {
	block.Predecessors = block.Predecessors[:0]
	for _, id := range predecessors {
		block.Predecessors = append(block.Predecessors, BlockId(id))
	}
}
func (cohereGraph) EachEdge(block *BasicBlock, visit func(successor ssa.BlockId, edge ssa.Edge)) {
	// Preserve EachSuccessor's order and duplicates: reverse postorder reverses
	// these edges, while MarkPredecessors deduplicates them itself.
	if terminal, ok := block.Terminal.(*MayThrow); ok {
		visit(ssa.BlockId(terminal.Next), ssa.Real)
		visit(ssa.BlockId(terminal.Handler), ssa.Exceptional)
		return
	}
	EachSuccessor(block.Terminal, func(id BlockId) { visit(ssa.BlockId(id), ssa.Real) })
}
func (cohereGraph) InstructionCount(function *Function, block *BasicBlock) int {
	return len(block.Instructions)
}
func (cohereGraph) SetInstructionOrder(function *Function, block *BasicBlock, index int, order ssa.EvaluationOrder) {
	function.Instructions[block.Instructions[index]].Order = EvaluationOrder(order)
}
func (cohereGraph) SetTerminalOrder(block *BasicBlock, order ssa.EvaluationOrder) {
	switch terminal := block.Terminal.(type) {
	case *Return:
		terminal.Order = EvaluationOrder(order)
	case *Unreachable:
		terminal.Order = EvaluationOrder(order)
	case *Goto:
		terminal.Order = EvaluationOrder(order)
	case *If:
		terminal.Order = EvaluationOrder(order)
	case *MayThrow:
		terminal.Order = EvaluationOrder(order)
	case *Throw:
		terminal.Order = EvaluationOrder(order)
	case *Choose:
		terminal.Order = EvaluationOrder(order)
	case *Yield:
		terminal.Order = EvaluationOrder(order)
	case *Suspend:
		// Build backfills a suspension's order itself.
	}
}

// Placeholder panics because flow's terminals have only real and exceptional edges: ReversePostorder asks
// for a placeholder only for a block reached by a used fallthrough, and EachEdge never reports
// ssa.Fallthrough. If it ever does, this is where that's caught.
func (cohereGraph) Placeholder(function *Function, block *BasicBlock) *BasicBlock {
	// Invariant: EachEdge never reports ssa.Fallthrough, the only edge ReversePostorder asks a placeholder for.
	panic("flow: cohereGraph.Placeholder is reached only through an ssa.Fallthrough edge, which EachEdge never reports")
}

func (cohereGraph) Phis(block *BasicBlock) []*ssa.Phi[Place] {
	// Invariant: Finalize runs only the passes that never call this; single assignment is built here until
	// #5jxpf6r head 2.
	panic("flow: cohereGraph.Phis unused until #5jxpf6r head 2")
}

func (cohereGraph) SetPhis(block *BasicBlock, phis []*ssa.Phi[Place]) {
	// Invariant: Finalize runs only the passes that never call this; single assignment is built here until
	// #5jxpf6r head 2.
	panic("flow: cohereGraph.SetPhis unused until #5jxpf6r head 2")
}

func (cohereGraph) EndsInReturn(block *BasicBlock) bool {
	// Invariant: Finalize runs only the passes that never call this; single assignment is built here until
	// #5jxpf6r head 2.
	panic("flow: cohereGraph.EndsInReturn unused until #5jxpf6r head 2")
}

// ThrowsAtLastInstruction is yes for a block that ends in MayThrow, the one terminal EachEdge reports an
// ssa.Exceptional edge from: its last instruction is the one that may throw, and the edge to its handler leaves
// before that instruction's definitions happen (ssa_builder.go's "A throw's edge", which cohere's construction
// adopted). No other block has an exceptional edge to ask about.
func (cohereGraph) ThrowsAtLastInstruction(function *Function, block *BasicBlock) bool {
	_, endsInMayThrow := block.Terminal.(*MayThrow)
	return endsInMayThrow
}

func (cohereGraph) EachInstructionPlace(
	function *Function, block *BasicBlock, index int, visit func(place *Place, role ssa.Role),
) {
	// Invariant: Finalize runs only the passes that never call this; single assignment is built here until
	// #5jxpf6r head 2.
	panic("flow: cohereGraph.EachInstructionPlace unused until #5jxpf6r head 2")
}

func (cohereGraph) IsContextStore(function *Function, block *BasicBlock, index int) bool {
	// Invariant: Finalize runs only the passes that never call this; single assignment is built here until
	// #5jxpf6r head 2.
	panic("flow: cohereGraph.IsContextStore unused until #5jxpf6r head 2")
}

func (cohereGraph) ContextStoreDefines(function *Function, block *BasicBlock, index int, place Place) bool {
	// Invariant: Finalize runs only the passes that never call this; single assignment is built here until
	// #5jxpf6r head 2.
	panic("flow: cohereGraph.ContextStoreDefines unused until #5jxpf6r head 2")
}

func (cohereGraph) EachTerminalPlace(block *BasicBlock, visit func(place *Place, role ssa.Role)) {
	// Invariant: Finalize runs only the passes that never call this; single assignment is built here until
	// #5jxpf6r head 2.
	panic("flow: cohereGraph.EachTerminalPlace unused until #5jxpf6r head 2")
}

func (cohereGraph) Parameters(function *Function) []Place {
	// Invariant: Finalize runs only the passes that never call this; single assignment is built here until
	// #5jxpf6r head 2.
	panic("flow: cohereGraph.Parameters unused until #5jxpf6r head 2")
}

func (cohereGraph) Returns(function *Function) *Place {
	// Invariant: Finalize runs only the passes that never call this; single assignment is built here until
	// #5jxpf6r head 2.
	panic("flow: cohereGraph.Returns unused until #5jxpf6r head 2")
}

func (cohereGraph) Declaration(function *Function, identifier ssa.IdentifierId) ssa.DeclarationId {
	// Invariant: Finalize runs only the passes that never call this; single assignment is built here until
	// #5jxpf6r head 2.
	panic("flow: cohereGraph.Declaration unused until #5jxpf6r head 2")
}

func (cohereGraph) Contextual(function *Function, declaration ssa.DeclarationId) bool {
	// Invariant: Finalize runs only the passes that never call this; single assignment is built here until
	// #5jxpf6r head 2.
	panic("flow: cohereGraph.Contextual unused until #5jxpf6r head 2")
}

func (cohereGraph) Mint(function *Function, original ssa.IdentifierId) ssa.IdentifierId {
	// Invariant: Finalize runs only the passes that never call this; single assignment is built here until
	// #5jxpf6r head 2.
	panic("flow: cohereGraph.Mint unused until #5jxpf6r head 2")
}

func (cohereGraph) Named(function *Function, identifier ssa.IdentifierId) bool {
	// Invariant: Finalize runs only the passes that never call this; single assignment is built here until
	// #5jxpf6r head 2.
	panic("flow: cohereGraph.Named unused until #5jxpf6r head 2")
}

func (cohereGraph) PlaceString(function *Function, identifier ssa.IdentifierId) string {
	// Invariant: Finalize runs only the passes that never call this; single assignment is built here until
	// #5jxpf6r head 2.
	panic("flow: cohereGraph.PlaceString unused until #5jxpf6r head 2")
}

func (cohereGraph) IdentifierOf(place Place) ssa.IdentifierId {
	// Invariant: Finalize runs only the passes that never call this; single assignment is built here until
	// #5jxpf6r head 2.
	panic("flow: cohereGraph.IdentifierOf unused until #5jxpf6r head 2")
}

func (cohereGraph) WithIdentifier(place Place, identifier ssa.IdentifierId) Place {
	// Invariant: Finalize runs only the passes that never call this; single assignment is built here until
	// #5jxpf6r head 2.
	panic("flow: cohereGraph.WithIdentifier unused until #5jxpf6r head 2")
}
