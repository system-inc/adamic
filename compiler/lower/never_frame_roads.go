package lower

import "github.com/microsoft/TypeScript/tsc/shim/ast"

// Each parameter records which carriers pass the mark to it. The nil key
// is the library endpoint, and a nil predecessor is the original reference.
type neverFrameRoads map[*ast.Symbol][]*ast.Symbol

// The ruling's "ends at" requires every visited parameter to reach the
// endpoint. Walk back from that call so a closed recursion can borrow a
// path out of its cycle. An unused parameter (callback) and a cycle without
// an endpoint (f_cycle_only) cannot appear in the backwards walk.
func (roads neverFrameRoads) reachEnd() bool {
	if _, found := roads[nil]; !found {
		return false
	}
	reached := map[*ast.Symbol]bool{nil: true}
	pending := []*ast.Symbol{nil}
	for len(pending) > 0 {
		parameter := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		for _, predecessor := range roads[parameter] {
			if !reached[predecessor] {
				reached[predecessor] = true
				pending = append(pending, predecessor)
			}
		}
	}
	return len(reached) == len(roads)
}
