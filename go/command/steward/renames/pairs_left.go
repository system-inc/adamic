package renames

// pairsLeft is the deleted and added files no rule has paired yet.
type pairsLeft struct {
	deleted map[string]bool
	added   map[string]bool
}

// take keeps the pairs whose files are both still unpaired, in order, and marks them paired.
func (unpaired pairsLeft) take(pairs []renamed) []renamed {
	var taken []renamed
	for _, pair := range pairs {
		if unpaired.deleted[pair.oldPath] && unpaired.added[pair.newPath] {
			delete(unpaired.deleted, pair.oldPath)
			delete(unpaired.added, pair.newPath)
			taken = append(taken, pair)
		}
	}
	return taken
}
