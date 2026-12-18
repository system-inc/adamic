package unit_key

import (
	"fmt"

	"github.com/system-inc/adamic/go/command/steward/unit_key/build_floor"
)

// A buildSiteReading is what a unit's own build and exec sites say of its key: the reasons they key it on the whole
// tree, and the sites the floor's baseline holds, which key nothing.
type buildSiteReading struct {
	wide     []string
	shadowed []string
	// runsGo says where the unit's tests build or run go at run time, with the number of such sites, empty when they
	// don't: the unit's modules are keyed whole for it.
	runsGo  string
	verdict build_floor.Verdict
}

// buildSites reads the build and exec sites of the files a unit's test binary compiles, and judges each against what
// the unit's key reads (readFiles): a test that builds or runs a package its key doesn't hold passes stale after that
// package moves, so the unit is keyed on the whole tree for it. A site the floor can't read is wide too, unless the
// baseline holds it. The directory is the unit's package directory.
func (keyer *Keyer) buildSites(unit Unit, directory string, readFiles []string) (buildSiteReading, error) {
	closureFiles, closureError := keyer.checkoutFiles(unit.Package)
	if closureError != nil {
		return buildSiteReading{}, closureError
	}
	gitlinks := []string{}
	for _, file := range readFiles {
		if _, isGitlink := keyer.tree.Gitlinks()[file]; isGitlink {
			gitlinks = append(gitlinks, file)
		}
	}
	verdict := keyer.floor.Judge(build_floor.Unit{
		Package:   unit.Package,
		Directory: directory,
		Module:    keyer.listing.module,
		Closure:   closureFiles,
		Reads:     readFiles,
		Gitlinks:  gitlinks,
		Compilers: keyer.compilerPackages(directory),
	})
	reading := buildSiteReading{verdict: verdict}
	for _, site := range verdict.Wide {
		reading.wide = append(reading.wide, fmt.Sprintf("a build site: %s", site))
	}
	for _, site := range verdict.Shadowed {
		reading.shadowed = append(reading.shadowed, fmt.Sprintf("a build site the baseline holds: %s", site))
	}
	if len(verdict.RunsGo) > 0 {
		reading.runsGo = verdict.RunsGo[0].String()
		if len(verdict.RunsGo) > 1 {
			reading.runsGo += fmt.Sprintf(" (and %d more)", len(verdict.RunsGo)-1)
		}
	}
	return reading, nil
}
