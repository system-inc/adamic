package lower

import "github.com/system-inc/adamic/go/compiler/ir"

// flowGraph is newAllocationFlowGraph for a lowering pass, and iterableViewFlowGraph is
// newIterableViewFlowGraph for one: each notes which functions the graph took to never run
// (noteFlowDead), so checkFlowLiveness can hold lowering to that once nothing more changes the
// program. Every graph lowering builds is built through one of them.
func (lowering *lowering) flowGraph(program *ir.Program) *allocationFlowGraph {
	return lowering.noteFlowDead(newAllocationFlowGraph(program))
}

func (lowering *lowering) iterableViewFlowGraph(program *ir.Program) *allocationFlowGraph {
	return lowering.noteFlowDead(newIterableViewFlowGraph(program))
}

// noteFlowDead adds the functions graph took to never run to flowDead, and hands graph back.
func (lowering *lowering) noteFlowDead(graph *allocationFlowGraph) *allocationFlowGraph {
	for function, running := range graph.running {
		if !running {
			if lowering.flowDead == nil {
				lowering.flowDead = map[int]bool{}
			}
			lowering.flowDead[function] = true
		}
	}
	return graph
}
