package flow

// dominanceTree is the immediate-dominator array over Function.Blocks, by position in that slice.
type dominanceTree struct {
	// position maps a block id to its index in Function.Blocks, which is reverse postorder.
	position map[BlockId]int
	// immediate[i] is the index of block i's immediate dominator; the entry is its own.
	immediate []int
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
