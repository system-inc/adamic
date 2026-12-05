package build_cache

import (
	"slices"
	"strings"
)

// A housePlace is a set of machine files the house stamps by one digest (#shadow, planner.HousePlace): the paths its
// stamper wrote a line for (members), and every path under a directory it holds whole (held) but one under a name it
// sets aside on some box (except). The stamper writes all of it into the handed file, so adamic reads the place's rule
// from the house, never a copy of the planner's that could drift from it.
type housePlace struct {
	name, digest string
	held, except []string
	members      map[string]bool
}

// covers says whether path is the place's: a member, or under a held directory and under none it sets aside, a probe
// that missed inside a held directory among them.
func (place housePlace) covers(path string) bool {
	under := func(directory string) bool { return path == directory || strings.HasPrefix(path, directory+"/") }
	if slices.ContainsFunc(place.except, under) {
		return false
	}
	return place.members[path] || slices.ContainsFunc(place.held, under)
}
