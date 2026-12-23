package whole_run_paths

import (
	"slices"
	"strings"
)

// List is what decides which tests a merge may skip: Paths, wholeRunPaths' entries, each a folder and all below it when
// it ends in a slash and that one file or submodule when it doesn't, and what is never of it under those folders.
type List struct {
	Paths      []string
	NeverJudge NeverJudge
}

// Holds says a change to place, a file or a submodule from the root, runs every test, as Loom reads the list: ListPath
// itself, a path an entry names alone, whatever neverJudge says, and a file below a listed folder that neverJudge
// doesn't name.
func (list List) Holds(place string) bool {
	if place == ListPath || slices.Contains(list.Paths, place) {
		return true
	}
	return !list.NeverJudge.Names(place) && slices.ContainsFunc(list.Paths, func(entry string) bool {
		return strings.HasSuffix(entry, "/") && strings.HasPrefix(place, entry)
	})
}
