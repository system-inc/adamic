package unit_key

import (
	"slices"
	"strings"
)

// A SetMatcher is what a unit's reads and folders parts hold of the tree as sets: the directories whose every entry
// they value, so an entry added to one or taken out of it moves the key. It is made by the calls that value those parts
// (readSet, readSetWithCompilers, foldersPart), as PathMatcher is, and an audit of a test's listing of a tree directory
// holds the listing to it (Adamic Loom's ruling on #dx89306: a listed directory is held only as a set). A directory is
// held as a set when a reads line's glob matches every name beneath it, when a generated list holds every file under
// it, when it lies in a submodule the reads part holds at its commit, or when it is the folder of a package the unit's
// builds reach (Holds): each values whatever is there at keying time. The tree tracks nothing inside a submodule, so
// there a glob, a generated list or a package's folder values no name, and its commit alone holds a directory. A
// folder beneath a package's own is no set of the package's: a package directory added there owns its own files, so a
// listing of it gains an entry and the key doesn't move (Adamic Loom's delta reads on #dx89306, seq 313872 and 313907).
type SetMatcher struct {
	// Folders are the folders of the packages the unit's builds reach, each held by the names directly in it and
	// nothing further down.
	Folders []string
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
	sets.Folders = appendNew(sets.Folders, other.Folders)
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

// Holds says whether the reads or the folders part holds directory, a path from the tree's root ("." for the root), as
// a set, and the rule that says so.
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
	if slices.Contains(sets.Folders, directory) {
		return true, "its folders part holds every name directly in " + directory
	}
	return false, ""
}

// globHoldsEveryName says a reads line's glob matches every name beneath directory: its literal head is a prefix of
// the directory's path and a slash, and stars alone follow it, since a star spans directories (executors.Match).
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
