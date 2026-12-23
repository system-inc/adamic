package audit_reads

import (
	"strings"

	"github.com/system-inc/adamic/go/command/steward/unit_key"
)

// The ways a run reaches a path that a finding names: by its content, listing it, or looking it up.
const (
	wayContent = "content"
	wayListing = "listing"
	wayLookup  = "lookup"
)

// Held is what a unit's key holds of the tree, as unit_key's Result says it (Declared, Beyond, ReadNames, Sets): what
// its declared parts hold by content, what the rest of it holds, the paths it holds by name alone, and the directories
// its reads and folders parts hold as sets.
type Held struct {
	Declared unit_key.PathMatcher
	Beyond   unit_key.PathMatcher
	Names    map[string]bool
	Sets     unit_key.SetMatcher
	// ModulesWhole says the key's modules part hashes each module file Beyond names, so an edit anywhere in one moves
	// the key. A key without it holds only the entries of the modules its build reaches, which an edit elsewhere in
	// the file leaves as they were.
	ModulesWhole bool
}

// holdsEntriesOf says relative is a module file the key holds by entries alone, so its content is outside the key.
func (held Held) holdsEntriesOf(relative string) bool {
	_, inModules := held.Beyond.Files[relative]
	return inModules && !held.ModulesWhole && held.Beyond.Anything == ""
}

// heldContent is why a content read of relative is no finding, "" when it is one: a declared part holds it, or, for a
// path inside a submodule, the submodule's gitlink, which a reads line can name. A read the key holds only beyond its
// declared parts, or by name alone, is a finding (Adamic Loom's ruling 1 on #v5qe2nm: the check fails closed).
func (held Held) heldContent(relative, gitlink string) string {
	if reads, rule := held.Declared.Reads(relative); reads {
		return rule
	}
	if gitlink != "" {
		if reads, rule := held.Declared.Reads(gitlink); reads {
			return rule
		}
	}
	return ""
}

// heldLookup says the key holds a lookup of relative, a tracked file, which asks whether and as what it is there: the
// key holds it by content, any part of it, or by name, or holds the submodule it lies in (Adamic Loom's ruling M4 on
// #dx89306). A lookup of a tree directory is held when the key holds the directory as a set or holds a file beneath
// it, so the directory is there while the key holds what it holds. A directory whose only content is a package of its
// own is held by neither, since taking that package out takes the directory out and moves no key that doesn't hold a
// file of it (her delta read, seq 313907).
func (held Held) heldLookup(relative, gitlink string, directory bool) bool {
	for _, path := range []string{relative, gitlink} {
		if path == "" {
			continue
		}
		declared, _ := held.Declared.Reads(path)
		beyond, _ := held.Beyond.Reads(path)
		if declared || beyond || held.Names[path] {
			return true
		}
	}
	if !directory {
		return false
	}
	if listed, _ := held.Sets.Holds(relative); listed {
		return true
	}
	for _, matcher := range []unit_key.PathMatcher{held.Declared, held.Beyond} {
		for file := range matcher.Files {
			if strings.HasPrefix(file, relative+"/") || relative == "." {
				return true
			}
		}
	}
	return false
}

// heldListing says the key holds a listing of relative, a tree directory: its reads part holds it as a set by a glob,
// an under or a submodule, or its folders part as the folder of a package the unit's builds reach, every entry valued,
// so an entry added to it or taken out of it moves the key (Adamic Loom's ruling M5 on #dx89306). A file the key holds
// beneath it holds no listing, nor does a package it lies beneath: a package directory added to it owns its own files,
// so the listing gains an entry and the key doesn't move (her delta read, seq 313872).
func (held Held) heldListing(relative string) bool {
	listed, _ := held.Sets.Holds(relative)
	return listed
}

// whyFinding is what a finding says of how the key holds relative, reached by the way it was: beyond its declared
// parts, a module file's entries alone, by name alone, or not at all for a content read; by no part of the key for a
// lookup; by no set for a listing.
// A listing's says an entry added may not move the key, since a glob that matches some names and not every one, such as
// `<directory>/**/*.go`, holds no set and still moves the key for an entry it matches.
func (held Held) whyFinding(relative string, way string) string {
	switch way {
	case wayLookup:
		return "looked up, and no part of the key holds it by content or by name"
	case wayListing:
		return "listed, and no part of the key holds it as a set, so an entry added to it may not move the key"
	}
	if held.holdsEntriesOf(relative) {
		return "its modules part holds the entries its build reaches and not the file, so an edit elsewhere in it " +
			"may not move the key"
	}
	if reads, rule := held.Beyond.Reads(relative); reads {
		return "held only beyond the unit's declared parts: " + rule
	}
	if held.Names[relative] {
		return "held by name alone, so an edit to it moves nothing"
	}
	return "no part of the key holds it"
}

// findingKind is the kind of a finding of relative, reached by the way it was. The rest of a key holds files one by one
// in its modules part alone (unit_key.Result's Beyond), and holds such a file only where it hashes it whole.
func (held Held) findingKind(relative string, way string) FindingKind {
	switch way {
	case wayLookup:
		return FindingLookup
	case wayListing:
		return FindingListing
	}
	if _, inModules := held.Beyond.Files[relative]; inModules && !held.holdsEntriesOf(relative) {
		return FindingModules
	}
	return FindingFile
}
