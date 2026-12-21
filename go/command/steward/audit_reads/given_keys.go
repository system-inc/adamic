package audit_reads

import (
	"fmt"
	"slices"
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

// Submodule says relative is a submodule's path given or lies under one.
func (given GivenKeys) Submodule(relative string) bool {
	return slices.ContainsFunc(given.Submodules, func(submodule string) bool {
		return relative == submodule || strings.HasPrefix(relative, submodule+"/")
	})
}

// Held is what the unit's key given holds.
func (given GivenKeys) Held(importPath string) (Held, error) {
	held, found := given.Holdings[importPath]
	if !found {
		return Held{}, fmt.Errorf("no key is given for %s", importPath)
	}
	return held, nil
}
