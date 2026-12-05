package repo_walk

type origins map[origin]bool

// add puts every origin of more into into, and says whether into grew.
func (into origins) add(more origins) bool {
	grew := false
	for each := range more {
		if !into[each] {
			into[each] = true
			grew = true
		}
	}
	return grew
}
