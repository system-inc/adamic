package unit_key

import (
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// A SetMatcher is what a unit's reads part holds of the tree as sets: the directories whose every entry it values, so
// an entry added to one or taken out of it moves the key. It is made by the calls that value the reads part (readSet,
// readSetWithCompilers), as PathMatcher is, and an audit of a test's listing of a tree directory holds the listing to
// it (Adamic Loom's ruling on #dx89306: a listed directory is held only as a set). A directory is held as a set when a
// reads line's glob matches every name beneath it, when a generated list holds every file under it, or when it lies in
// a submodule the reads part holds at its commit (Holds): each values whatever is beneath at keying time. A directory
// whose nearest package is one whose own files the reads part holds is that package's own (Owns), which pins that the
// directory is there but holds no listing of it, since a package directory added beneath it owns its own files and the
// owner's key doesn't move (Adamic Loom's delta read on #dx89306, seq 313872).
type SetMatcher struct {
	// Owners are the package directories, from the tree's root, whose own files the reads part holds (ownedFiles).
	Owners map[string]bool
	// Globs are the reads lines' globs, read by content or by name alone.
	Globs []string
	// Unders are the directories, each ending in a slash, a generated list holds every file under.
	Unders []string
	// Gitlinks are the submodules the reads part holds whole, at their commits.
	Gitlinks []string
	// Packages are every package directory of the tree's module, and Submodules every gitlink of the tree: what an
	// owner's nearest package is read against, a directory inside a submodule being no package's own.
	Packages   map[string]bool
	Submodules []string
}

// Add makes sets hold what other holds too.
func (sets *SetMatcher) Add(other SetMatcher) {
	if sets.Owners == nil {
		sets.Owners = map[string]bool{}
	}
	maps.Copy(sets.Owners, other.Owners)
	sets.Globs = appendNew(sets.Globs, other.Globs)
	sets.Unders = appendNew(sets.Unders, other.Unders)
	sets.Gitlinks = appendNew(sets.Gitlinks, other.Gitlinks)
	if other.Packages != nil {
		sets.Packages = other.Packages
	}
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

// Owns says whether directory, a path from the tree's root, lies in a package whose own files the reads part holds,
// its nearest package being an owner, and the rule that says so: the key holds that the directory is there, and never
// a listing of it (Holds).
func (sets SetMatcher) Owns(directory string) (bool, string) {
	inSubmodule := slices.ContainsFunc(sets.Submodules, func(gitlink string) bool {
		return directory == gitlink || strings.HasPrefix(directory, gitlink+"/")
	})
	if inSubmodule || sets.Packages == nil {
		return false, ""
	}
	// Ignored: the packages are a map, which answers without error.
	owner, found, _ := reads_lines.NearestPackage(path.Clean(directory), func(candidate string) (bool, error) {
		return sets.Packages[candidate], nil
	})
	if found && sets.Owners[owner] {
		return true, "it lies in the package " + owner + ", whose own files its reads part holds"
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
