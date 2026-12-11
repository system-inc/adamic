package lower

import "github.com/system-inc/adamic/go/compiler/ir"

// accessorReach is which allocations own an accessor of each name, judged per allocation over every
// module by the may-flow graph the lazy view rule reads (lowering_view_lazy.go), never by the name alone
// (Compiler and Lower, Nov 1, #c7w6j0y). It numbers the allocation sites of a copy of the program,
// so the real program's are still graphFlows' to number (cycle_finder.go).
type accessorReach struct {
	graph  *allocationFlowGraph
	owners map[int]map[string]bool
}

// owner is whether one of the allocations owns an accessor named name. Unknown reach counts as
// reaching one, so it fails closed.
func (reach *accessorReach) owner(allocations ir.AllocationSet, name string) bool {
	if allocations.Unknown {
		return true
	}
	for _, site := range allocations.Sites {
		if reach.owners[site][name] {
			return true
		}
	}
	return false
}
