package build_floor

import (
	_ "embed"
	"encoding/json"
	"path"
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
// ruled by hand. Its compiler sites are a class of their own (compilerSite): a C compiler's arguments are what it
// reads, so how many of them the floor can't see is counted apart (CompilerCount) from the rest (Count). Its product
// input sites are another (productInputSite), counted apart (ProductInputCount) and held, never shadowed (Holds). Each
// class only shrinks: a change that adds a site raises its count and says why. A baseline that doesn't parse holds
// none, so every site it would have shadowed or held keys wide, never one shadowed by a file no one can read.
type Baseline struct {
	shadowed             map[siteName]bool
	compilerShadowed     map[siteName]bool
	productInputShadowed map[siteName]bool
	ruled                map[siteName]ruledSite
}

// compilerTools are the named tools whose arguments are what they read: its sources and its include directories.
var compilerTools = map[string]bool{"clang": true, "clang++": true, "gcc": true, "g++": true, "cc": true, "c++": true}

// compilerSite says a site runs a C compiler the floor names, by its program alone: whatever the floor can't read of
// it, the walker's own unread roles or the arguments toolArguments can't place, such a site is the baseline's compiler
// class, held in its compilerSites and nowhere else, so the compiler count is every compiler run the floor can't see.
func compilerSite(site build_sites.Site) bool {
	return site.Kind == "Exec" && !site.Go && site.Program.Known && compilerTools[path.Base(site.Program.Text)]
}

// productInputSite says a site gives a product's Inputs.Files paths (build_sites' "Inputs" kind). One the floor can't
// read is the baseline's product input class, held in its productInputSites and nowhere else: a product is built from
// its inputs, so a path the floor can't read may be a file the unit reads that its key doesn't hold, the very read
// the key exists to hold. Only a trace can show it isn't, so no unit with a site in this class reuses a verdict until
// a whole traced run of it reads nothing outside its key: the floor puts such a site in its verdict's Held, and a
// unit with any is never reused (unit_key's Result.Held, whole_suite's reusableOf). A site leaves the class when the
// walker reads it or a trace of every unit that has it reads clean.
func productInputSite(site build_sites.Site) bool {
	return site.Kind == "Inputs"
}

// ParseBaseline is the baseline a baseline file holds, and the error that says why a file holds none.
func ParseBaseline(content []byte) (Baseline, error) {
	var file struct {
		Sites             []siteName  `json:"sites"`
		CompilerSites     []siteName  `json:"compilerSites"`
		ProductInputSites []siteName  `json:"productInputSites"`
		Ruled             []ruledSite `json:"ruled"`
	}
	held := Baseline{
		shadowed:             map[siteName]bool{},
		compilerShadowed:     map[siteName]bool{},
		productInputShadowed: map[siteName]bool{},
		ruled:                map[siteName]ruledSite{},
	}
	if decodeError := json.Unmarshal(content, &file); decodeError != nil {
		return held, decodeError
	}
	for _, site := range file.Sites {
		held.shadowed[site] = true
	}
	for _, site := range file.CompilerSites {
		held.compilerShadowed[site] = true
	}
	for _, site := range file.ProductInputSites {
		held.productInputShadowed[site] = true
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

// Shadows says whether the baseline holds a site of the package at importPath, in the site's class: a compiler site in
// compilerSites, every other site in sites. A product input site is never shadowed, whatever list names it: one the
// baseline holds is held (Holds), and one it doesn't keys wide.
func (baseline Baseline) Shadows(importPath string, site build_sites.Site) bool {
	name := siteName{Package: importPath, Function: site.Function, CallHash: site.CallHash}
	if compilerSite(site) {
		return baseline.compilerShadowed[name]
	}
	if productInputSite(site) {
		return false
	}
	return baseline.shadowed[name]
}

// Holds says whether the baseline holds a product input site of the package at importPath in productInputSites: such
// a site keys nothing, and holds its unit from reusing a verdict (productInputSite).
func (baseline Baseline) Holds(importPath string, site build_sites.Site) bool {
	name := siteName{Package: importPath, Function: site.Function, CallHash: site.CallHash}
	return productInputSite(site) && baseline.productInputShadowed[name]
}

// ruling is the row that rules a site, and whether one does.
func (baseline Baseline) ruling(importPath string, site build_sites.Site) (ruledSite, bool) {
	row, found := baseline.ruled[siteName{Package: importPath, Function: site.Function, CallHash: site.CallHash}]
	return row, found
}

// Count is the number of sites the baseline shadows outside its compiler and product input classes.
func (baseline Baseline) Count() int {
	return len(baseline.shadowed)
}

// ProductInputCount is the number of product input sites the baseline shadows: the paths given a product's
// Inputs.Files that the floor can't read, each a unit's read no key may hold.
func (baseline Baseline) ProductInputCount() int {
	return len(baseline.productInputShadowed)
}

// CompilerCount is the number of compiler sites the baseline shadows: the C compiler runs whose arguments the floor
// can't read.
func (baseline Baseline) CompilerCount() int {
	return len(baseline.compilerShadowed)
}
