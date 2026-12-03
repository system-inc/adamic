package flow

// SuspensionGraph is the narrow view state cutting needs from a flow graph. The shared
// single assignment adapter supplies this view; cutting never reads SSA implementation files.
type SuspensionGraph interface {
	EntryBlock() BlockId
	BlockOrder() []BlockId
	Successors(BlockId, func(BlockId))
	Suspension(BlockId) (BlockId, BlockId, bool)
}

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

type AsyncRegions struct {
	Roots  []BlockId
	Blocks [][]BlockId
	Owner  map[BlockId]int
}

func CutAsync(function *Function) AsyncRegions { return CutSuspensionGraph(suspensionGraph{function}) }

// CutSuspensionGraph promotes joins reached from different roots until each block belongs
// to exactly one region. Only Suspend and Yield leave; crossing a synchronous region edge is a jump.
func CutSuspensionGraph(graph SuspensionGraph) AsyncRegions {
	order := graph.BlockOrder()
	roots := map[BlockId]bool{graph.EntryBlock(): true}
	for _, id := range order {
		if fulfilled, rejected, ok := graph.Suspension(id); ok {
			roots[fulfilled] = true
			roots[rejected] = true
		}
	}
	for {
		owners := map[BlockId]BlockId{}
		changed := false
		for _, root := range order {
			if !roots[root] {
				continue
			}
			pending := []BlockId{root}
			visited := map[BlockId]bool{}
			for len(pending) > 0 {
				id := pending[len(pending)-1]
				pending = pending[:len(pending)-1]
				if visited[id] || (id != root && roots[id]) {
					continue
				}
				visited[id] = true
				if owner, ok := owners[id]; ok && owner != root {
					roots[id] = true
					changed = true
					continue
				}
				owners[id] = root
				if _, _, suspends := graph.Suspension(id); !suspends {
					graph.Successors(id, func(next BlockId) { pending = append(pending, next) })
				}
			}
		}
		if changed {
			continue
		}
		result := AsyncRegions{Owner: map[BlockId]int{}}
		indices := map[BlockId]int{}
		for _, id := range order {
			if roots[id] {
				indices[id] = len(result.Roots)
				result.Roots = append(result.Roots, id)
				result.Blocks = append(result.Blocks, nil)
			}
		}
		for _, id := range order {
			owner, ok := owners[id]
			if !ok {
				// Invariant: Finalize leaves only blocks the entry reaches, so the walk from some root owns each.
				panic("flow: block has no suspension region")
			}
			index := indices[owner]
			result.Owner[id] = index
			result.Blocks[index] = append(result.Blocks[index], id)
		}
		return result
	}
}
