package unit_key

import (
	"slices"
	"strings"
)

// A SetMatcher is what a unit's reads part holds of the tree as sets: the directories whose every entry it values, so
// an entry added to one or taken out of it moves the key. It is made by the calls that value the reads part (readSet,
// readSetWithCompilers), as PathMatcher is, and an audit of a test's listing of a tree directory holds the listing to
// it (Adamic Loom's ruling on #dx89306: a listed directory is held only as a set). A directory is held as a set when a
// reads line's glob matches every name beneath it, when a generated list holds every file under it, or when it lies in
// a submodule the reads part holds at its commit (Holds): each values whatever is beneath at keying time. The tree
// tracks nothing inside a submodule, so there a glob or a generated list values no name, and its commit alone holds a
// directory. A package
// whose own files the reads part holds holds no set: a package directory added beneath it owns its own files, so a
// listing gains an entry and the key doesn't move, and a directory whose only content is such a package is pinned by
// nothing (Adamic Loom's delta reads on #dx89306, seq 313872 and 313907).
type SetMatcher struct {
	// Globs are the reads lines' globs, read by content or by name alone.
	Globs []string
	// Unders are the directories, each ending in a slash, a generated list holds every file under.
	Unders []string
	// Gitlinks are the submodules the reads part holds whole, at their commits.
	Gitlinks []string
	// Submodules are every submodule of the tree, held or not: inside one, Gitlinks alone hold a directory.
	Submodules []string
}

// Add makes sets hold what other holds too.
func (sets *SetMatcher) Add(other SetMatcher) {
	sets.Globs = appendNew(sets.Globs, other.Globs)
	sets.Unders = appendNew(sets.Unders, other.Unders)
	sets.Gitlinks = appendNew(sets.Gitlinks, other.Gitlinks)
	sets.Submodules = appendNew(sets.Submodules, other.Submodules)
}

// appendNew is held with each of more it doesn't hold yet, in order, in a slice of its own.
func appendNew(held []string, more []string) []string {
	joined := slices.Clone(held)
	for _, each := range more {
		if !slices.Contains(joined, each) {
			joined = append(joined, each)
		}
	}
	return joined
}

// Holds says whether the reads part holds directory, a path from the tree's root ("." for the root), as a set, and
// the rule that says so.
func (sets SetMatcher) Holds(directory string) (bool, string) {
	for _, gitlink := range sets.Gitlinks {
		if directory == gitlink || strings.HasPrefix(directory, gitlink+"/") {
			return true, "its reads part holds the submodule " + gitlink + " at its commit"
		}
	}
	for _, submodule := range sets.Submodules {
		if directory == submodule || strings.HasPrefix(directory, submodule+"/") {
			return false, ""
		}
	}
	for _, under := range sets.Unders {
		if directory+"/" == under || strings.HasPrefix(directory+"/", under) {
			return true, "its reads part holds every file under " + under
		}
	}
	for _, glob := range sets.Globs {
		if globHoldsEveryName(glob, directory) {
			return true, "its reads part's glob " + glob + " holds every name under " + directory
		}
	}
	return false, ""
}

// globHoldsEveryName says a reads line's glob matches every name beneath directory: its literal head is a prefix of
// the directory's path and a slash, and stars alone follow it, since a star spans directories (reads_glob.Match).
func globHoldsEveryName(glob, directory string) bool {
	literal := glob
	if end := strings.IndexAny(glob, "*?[\\"); end >= 0 {
		literal = glob[:end]
	}
	rest := glob[len(literal):]
	if rest == "" || strings.Trim(rest, "*") != "" {
		return false
	}
	prefix := directory + "/"
	if directory == "." {
		prefix = ""
	}
	return strings.HasPrefix(prefix, literal)
}
