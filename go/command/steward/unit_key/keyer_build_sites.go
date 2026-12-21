package unit_key

import (
	"fmt"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/unit_key/build_floor"
)

// A buildSiteReading is what a unit's own build and exec sites say of its key: the reasons they key it on the whole
// tree, the sites the floor's baseline shadows, which key nothing, and the product input sites it holds, which key
// nothing and hold the unit from reuse.
type buildSiteReading struct {
	wide     []string
	shadowed []string
	held     []string
	// runsGo says where the unit's tests build or run go at run time, with the number of such sites, empty when they
	// don't: the unit's modules are keyed whole for it.
	runsGo  string
	verdict build_floor.Verdict
}

// buildSites reads the build and exec sites of the files a unit's test binary compiles, and judges each against what
// the unit's key reads (readFiles): a test that builds or runs a package its key doesn't hold passes stale after that
// package moves, so the unit is keyed on the whole tree for it. A site the floor can't read is wide too, unless the
// baseline holds it. A Go file the closure holds only because a package embeds it (packageClosure's unrun) is bytes
// in the binary, never run there, so the floor counts it among the files the key reads and doesn't walk it. The
// directory is the unit's package directory, and reached the packages of its closure and its declared compilers'
// closures, which a ruled site's listed packages are checked against.
func (keyer *Keyer) buildSites(
	unit Unit,
	directory string,
	readFiles []string,
	reached []*listedPackage,
) (buildSiteReading, error) {
	closureFiles, closureError := keyer.checkoutFiles(unit.Package)
	if closureError != nil {
		return buildSiteReading{}, closureError
	}
	held, heldError := keyer.closureOf(unit.Package)
	if heldError != nil {
		return buildSiteReading{}, heldError
	}
	unrun := []string{}
	for _, file := range held.unrun {
		relative, within, relativeError := keyer.tree.Relative(file)
		if relativeError != nil {
			return buildSiteReading{}, relativeError
		}
		if within {
			unrun = append(unrun, relative)
		}
	}
	slices.Sort(unrun)
	gitlinks := []string{}
	for _, file := range readFiles {
		if _, isGitlink := keyer.tree.Gitlinks()[file]; isGitlink {
			gitlinks = append(gitlinks, file)
		}
	}
	// A test variant is named by its package's path and the variant it builds for ("p [p.test]"), and holds the
	// package's files as the plain path does.
	reachedPaths := []string{}
	for _, listed := range reached {
		importPath, _, _ := strings.Cut(listed.ImportPath, " ")
		reachedPaths = append(reachedPaths, importPath)
	}
	slices.Sort(reachedPaths)
	verdict := keyer.floor.Judge(build_floor.Unit{
		Package:   unit.Package,
		Directory: directory,
		Module:    keyer.listing.module,
		Closure:   closureFiles,
		Unrun:     unrun,
		Reads:     readFiles,
		Gitlinks:  gitlinks,
		Compilers: keyer.compilerPackages(directory),
		Packages:  slices.Compact(reachedPaths),
	})
	reading := buildSiteReading{verdict: verdict}
	for _, site := range verdict.Wide {
		reading.wide = append(reading.wide, fmt.Sprintf("a build site: %s", site))
	}
	for _, site := range verdict.Shadowed {
		reading.shadowed = append(reading.shadowed, fmt.Sprintf("a build site the baseline holds: %s", site))
	}
	for _, site := range verdict.Held {
		reading.held = append(reading.held, fmt.Sprintf("a product input the floor can't read: %s", site))
	}
	if len(verdict.RunsGo) > 0 {
		reading.runsGo = verdict.RunsGo[0].String()
		if len(verdict.RunsGo) > 1 {
			reading.runsGo += fmt.Sprintf(" (and %d more)", len(verdict.RunsGo)-1)
		}
	}
	return reading, nil
}
