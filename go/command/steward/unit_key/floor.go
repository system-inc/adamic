package unit_key

import (
	"fmt"
	"slices"
)

// A Floor is how a key treats a unit whose tests may build or run a package outside the key. A unit's key holds the
// files its test binary compiles, its declared reads and its declared compilers' closures; a test that runs a program
// the key doesn't hold, or builds a package it doesn't, passes stale when that program's files move, and the key can't
// see it. The floor closes the shape: a unit it finds that may do so keys on the whole tree.
//
// The floor is part of the key, so a record made under one floor is never read under another.
type Floor string

const (
	// FloorNone is the key as Loom's line ran it: no unit is widened. The line's build floor (planner/buildfloor.go,
	// the walker of every build and exec site of a unit's sources) was a flag the line kept off, so this is the key its
	// fast landings were made under, with the gap that leaves.
	FloorNone Floor = "none"
	// FloorExec keys a unit on the whole tree when its closure holds a package of the tree's own module that imports
	// os/exec, so the unit may run any program in the tree. It is wider than the line's walker, which reads each site
	// and keys wide only the ones it can't place, and never narrower: a package that runs a program imports os/exec, and
	// a test that builds a package does so through it.
	FloorExec Floor = "exec"
)

// execImports are the imports that let a package run a program.
var execImports = []string{"os/exec"}

// wideSites are the reasons a unit's closure keys it on the whole tree under floor: for FloorExec, each package of the
// tree's own module in the closure that imports a package in execImports, sorted. None under FloorNone.
func (keyer *Keyer) wideSites(floor Floor, packages []*listedPackage) ([]string, error) {
	switch floor {
	case FloorNone:
		return nil, nil
	case FloorExec:
		sites := []string{}
		for _, listed := range packages {
			if listed.Standard || listed.Module == nil || !listed.Module.Main {
				continue
			}
			for _, imported := range execImports {
				if slices.Contains(listed.Imports, imported) {
					sites = append(sites, fmt.Sprintf("%s imports %s", listed.ImportPath, imported))
				}
			}
		}
		slices.Sort(sites)
		return slices.Compact(sites), nil
	}
	return nil, fmt.Errorf("the floor %q isn't one of %q or %q", floor, FloorNone, FloorExec)
}
