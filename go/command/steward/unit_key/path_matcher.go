package unit_key

import (
	"maps"
	"slices"
)

// A PathMatcher is what one part of a unit's key holds of the tree by content, taken from the very call that makes the
// part's value and never from a list kept beside it, so what the key says it holds is what it hashed. It is
// adamic-loom's planner PathMatcher (readmatch.go, the no-move check and the read check of #v5qe2nm), ported with the
// shapes this key has: a file by its path from the root, read by the part that holds it, and Anything for a part that
// holds every path.
type PathMatcher struct {
	// Files are paths from the tree's root a part holds by their content, each to the part that holds it.
	Files map[string]string
	// Anything, when set, is why the part holds every path.
	Anything string
}

// partMatcher holds files by their content, each held by part.
func partMatcher(part string, files ...[]string) PathMatcher {
	matcher := PathMatcher{Files: map[string]string{}}
	for _, list := range files {
		for _, file := range list {
			matcher.Files[file] = part
		}
	}
	return matcher
}

// Reads says whether the part holds path, a tracked path from the tree's root, by its content, and the rule that says
// so.
func (matcher PathMatcher) Reads(path string) (bool, string) {
	if matcher.Anything != "" {
		return true, matcher.Anything
	}
	if part, held := matcher.Files[path]; held {
		return true, "its " + part + " part reads " + path
	}
	return false, ""
}

// Add makes matcher hold what other holds too: a file two parts hold is the first's, and an Anything stays the first
// said.
func (matcher *PathMatcher) Add(other PathMatcher) {
	if matcher.Files == nil {
		matcher.Files = map[string]string{}
	}
	for file, part := range other.Files {
		if _, held := matcher.Files[file]; !held {
			matcher.Files[file] = part
		}
	}
	if matcher.Anything == "" {
		matcher.Anything = other.Anything
	}
}

// files are the paths the matcher holds by content, sorted.
func (matcher PathMatcher) files() []string {
	return slices.Sorted(maps.Keys(matcher.Files))
}
