package audit_reads

import (
	"fmt"
	"strings"
)

// GivenKeys are Keys given whole rather than read from a tree: its units by directory, its tracked files, its
// submodules' paths and what each unit's key holds, by the unit's import path. A unit none is given for has no key. A
// caller that holds a tree's keys already gives them so, a test among them, which holds an audit to a tree it never
// walks.
type GivenKeys struct {
	UnitDirectories map[string]string
	TrackedFiles    map[string]bool
	Submodules      []string
	Holdings        map[string]Held
}

// Units are the units given.
func (given GivenKeys) Units() map[string]string {
	return given.UnitDirectories
}

// Tracked says relative is a tracked file given.
func (given GivenKeys) Tracked(relative string) bool {
	return given.TrackedFiles[relative]
}

// Directory says a tracked file given lies beneath relative.
func (given GivenKeys) Directory(relative string) bool {
	for file := range given.TrackedFiles {
		if relative == "." || strings.HasPrefix(file, relative+"/") {
			return true
		}
	}
	return false
}

// Gitlink is the submodule given that relative lies in.
func (given GivenKeys) Gitlink(relative string) (string, bool) {
	return gitlinkOf(given.Submodules, relative)
}

// Held is what the unit's key given holds.
func (given GivenKeys) Held(importPath string) (Held, error) {
	held, found := given.Holdings[importPath]
	if !found {
		return Held{}, fmt.Errorf("no key is given for %s", importPath)
	}
	return held, nil
}
