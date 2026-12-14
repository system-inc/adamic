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
// the reading that shows the build it names isn't one the unit's run makes or reads.
type ruledSite struct {
	siteName
	Why string `json:"why"`
}

// A Baseline is the sites the floor can't read and keys nothing for, by package, function and call hash, and the sites
// ruled by hand. It only shrinks: a change that adds a site raises Count and says why. A baseline that doesn't parse
// holds none, so every site it would have shadowed keys wide, never one shadowed by a file no one can read.
type Baseline struct {
	shadowed map[siteName]bool
	ruled    map[siteName]string
}

// ParseBaseline is the baseline a baseline file holds, and the error that says why a file holds none.
func ParseBaseline(content []byte) (Baseline, error) {
	var file struct {
		Sites []siteName  `json:"sites"`
		Ruled []ruledSite `json:"ruled"`
	}
	held := Baseline{shadowed: map[siteName]bool{}, ruled: map[siteName]string{}}
	if decodeError := json.Unmarshal(content, &file); decodeError != nil {
		return held, decodeError
	}
	for _, site := range file.Sites {
		held.shadowed[site] = true
	}
	// A row short a field or its why rules nothing, so its site keys wide.
	for _, site := range file.Ruled {
		if site.Package == "" || site.Function == "" || len(site.CallHash) != 64 || strings.TrimSpace(site.Why) == "" {
			continue
		}
		held.ruled[site.siteName] = site.Why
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

// Ruling is the why of a site's ruling, or "" when no ruling holds it.
func (baseline Baseline) Ruling(importPath string, site build_sites.Site) string {
	return baseline.ruled[siteName{Package: importPath, Function: site.Function, CallHash: site.CallHash}]
}

// Count is the number of sites the baseline shadows.
func (baseline Baseline) Count() int {
	return len(baseline.shadowed)
}
