package flow

type suspensionGraph struct{ function *Function }

func (graph suspensionGraph) EntryBlock() BlockId { return graph.function.Entry }

func (graph suspensionGraph) BlockOrder() []BlockId {
	result := make([]BlockId, 0, len(graph.function.Blocks))
	for _, block := range graph.function.Blocks {
		result = append(result, block.Id)
	}
	return result
}

func (graph suspensionGraph) Successors(id BlockId, visit func(BlockId)) {
	block, ok := graph.function.Block(id)
	if !ok {
		// Invariant: cutting asks only for ids from BlockOrder and their successors, every one a block of the function.
		panic("flow: state cutting reached a missing block")
	}
	EachSuccessor(block.Terminal, visit)
}

func (graph suspensionGraph) Suspension(id BlockId) (BlockId, BlockId, bool) {
	block, _ := graph.function.Block(id)
	switch terminal := block.Terminal.(type) {
	case *Suspend:
		return terminal.Fulfilled, terminal.Rejected, true
	case *Yield:
		// A generator resumes only by its next step, so its one way back is both roots.
		return terminal.Next, terminal.Next, true
	case *Goto, *If, *Return, *Unreachable, *MayThrow, *Throw, *Choose:
		// Only an await or a yield leaves and comes back; every other terminal goes on in the same region.
	}
	return 0, 0, false
}
