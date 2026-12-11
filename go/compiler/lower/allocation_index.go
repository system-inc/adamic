package lower

import "github.com/microsoft/TypeScript/tsc/shim/checker"

// allocationIndex is one findCycles run's index for the two sweeps, so a node asks only the candidates whose names
// it can satisfy, or that can satisfy its own, never a scan of every candidate (Compiler's condition 2). Plain
// candidates are grouped by their names (allocationShape.key), each group indexed by the names it requires and the
// names it holds; a candidate that isn't plain is related to every node, so it's kept in a list of its own.
type allocationIndex struct {
	// views are the sweep's candidates, every one a node that isn't plain links to, and shapes the shapes road's.
	views  []cycleNode
	shapes []*checker.Type
	// shapeCount is len(f.shapes) when the index was built, so the shapes road rebuilds it if shapes grows.
	shapeCount int
	groups     []*allocationGroup
	groupOf    map[string]int
	// requiring is, by name, the groups that require it; holding the groups that hold it; unrequired the groups
	// that require nothing, which every plain node's names satisfy.
	requiring  map[string][]int
	holding    map[string][]int
	unrequired []int
	// looseViews and looseShapes are the candidates and shapes that aren't plain.
	looseViews  []cycleNode
	looseShapes []*checker.Type
	// related caches, by a plain node's key, the groups mayShareAllocation relates it to, and seen the groups a
	// plain target's required names are all held by, for the shapes road.
	related map[string][]int
	seen    map[string][]int
	// counts and marks are one query's scratch, by group: how many of a group's required names the node holds, and
	// the query a group was last added in.
	counts []int
	marks  []int
	query  int
}

// requiredBy adds to groups, once each, every group whose required names shape holds, counting, for each name shape
// holds, the groups requiring it: a group is reached when the count meets its required names.
//
// Mutates: finder is the cycle finder asking, whose count of allocation tests this adds each test to.
func (index *allocationIndex) requiredBy(finder *cycleFinder, shape *allocationShape, groups []int) []int {
	index.query++
	reached := groups
	touched := []int{}
	for name := range shape.held {
		for _, at := range index.requiring[name] {
			finder.allocationTests++
			if index.counts[at] == 0 {
				touched = append(touched, at)
			}
			index.counts[at]++
			if index.counts[at] == len(index.groups[at].shape.required) && index.marks[at] != index.query {
				index.marks[at] = index.query
				reached = append(reached, at)
			}
		}
	}
	for _, at := range touched {
		index.counts[at] = 0
	}
	for _, at := range index.unrequired {
		if index.marks[at] != index.query {
			index.marks[at] = index.query
			reached = append(reached, at)
		}
	}
	return reached
}

// holdersOf adds to groups every group holding all of shape's required names, not already among them, read from
// the fewest groups holding one of those names.
//
// Mutates: finder is the cycle finder asking, whose count of allocation tests this adds each test to.
func (index *allocationIndex) holdersOf(finder *cycleFinder, shape *allocationShape, groups []int) []int {
	index.query++
	for _, at := range groups {
		index.marks[at] = index.query
	}
	holders := groups
	add := func(at int) {
		if index.marks[at] != index.query {
			index.marks[at] = index.query
			holders = append(holders, at)
		}
	}
	if len(shape.required) == 0 {
		for at := range index.groups {
			add(at)
		}
		return holders
	}
	fewest := index.holding[shape.required[0]]
	for _, name := range shape.required[1:] {
		if len(index.holding[name]) < len(fewest) {
			fewest = index.holding[name]
		}
	}
	for _, at := range fewest {
		finder.allocationTests++
		if allocationHolds(index.groups[at].shape, shape) {
			add(at)
		}
	}
	return holders
}
