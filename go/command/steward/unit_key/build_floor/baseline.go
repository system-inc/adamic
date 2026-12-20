package build_floor

import (
	_ "embed"
	"encoding/json"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/unit_key/build_sites"
)

//go:embed baseline.json
var baselineFile []byte

// A siteName is a site by the package its file sits in, the walker's name of the function around it, and its call's
// hash (build_sites.Site.CallHash).
type siteName struct {
	Package  string `json:"package"`
	Function string `json:"function"`
	CallHash string `json:"callHash"`
}

// A ruledSite is a site read by hand and ruled: it shadows even a site the walker reads whole, and only with its why,
// the reading that shows the build it names isn't one the unit's run makes or reads. ListedPackages are the import
// paths of the packages the site's listing reads, which a why that says the key holds them can't check by itself: the
// floor checks them against each unit it judges (unitJudge.refusedRuling), and a row that names one the unit's key
// doesn't hold, or names none at all, stops shadowing its site. A site whose listing no test of the unit runs names an
// empty list, its why saying so. Naming a package names its imports too, since a closure that holds a package holds
// what it imports.
type ruledSite struct {
	siteName
	Why            string    `json:"why"`
	ListedPackages *[]string `json:"listedPackages,omitempty"`
}

// A Baseline is the sites the floor can't read and keys nothing for, by package, function and call hash, and the sites
// ruled by hand. It only shrinks: a change that adds a site raises Count and says why. A baseline that doesn't parse
// holds none, so every site it would have shadowed keys wide, never one shadowed by a file no one can read.
type Baseline struct {
	shadowed map[siteName]bool
	ruled    map[siteName]ruledSite
}

// ParseBaseline is the baseline a baseline file holds, and the error that says why a file holds none.
func ParseBaseline(content []byte) (Baseline, error) {
	var file struct {
		Sites []siteName  `json:"sites"`
		Ruled []ruledSite `json:"ruled"`
	}
	held := Baseline{shadowed: map[siteName]bool{}, ruled: map[siteName]ruledSite{}}
	if decodeError := json.Unmarshal(content, &file); decodeError != nil {
		return held, decodeError
	}
	for _, site := range file.Sites {
		held.shadowed[site] = true
	}
	// A row short a field or its why rules nothing, so its site keys wide. A row short its listed packages is held,
	// and the floor refuses it by name when it judges the site.
	for _, site := range file.Ruled {
		if site.Package == "" || site.Function == "" || len(site.CallHash) != 64 || strings.TrimSpace(site.Why) == "" {
			continue
		}
		held.ruled[site.siteName] = site
	}
	return held, nil
}

// DefaultBaseline is the baseline the tree holds, in baseline.json beside this file, and the error that says why the
// file holds none.
func DefaultBaseline() (Baseline, error) {
	return ParseBaseline(baselineFile)
}

// Shadows says whether the baseline holds a site of the package at importPath.
func (baseline Baseline) Shadows(importPath string, site build_sites.Site) bool {
	return baseline.shadowed[siteName{Package: importPath, Function: site.Function, CallHash: site.CallHash}]
}

// ruling is the row that rules a site, and whether one does.
func (baseline Baseline) ruling(importPath string, site build_sites.Site) (ruledSite, bool) {
	row, found := baseline.ruled[siteName{Package: importPath, Function: site.Function, CallHash: site.CallHash}]
	return row, found
}

// Count is the number of sites the baseline shadows.
func (baseline Baseline) Count() int {
	return len(baseline.shadowed)
}
