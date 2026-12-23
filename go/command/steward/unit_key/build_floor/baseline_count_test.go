package build_floor

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// baselineSiteCount, baselineCompilerSiteCount, baselineProductInputSiteCount and baselineRuledCount are how many
// sites baseline.json holds in each list. A change to the baseline changes them here in the same commit, so the
// residue of sites the floor can't read never grows or shrinks without a reviewer reading the number move: a new site
// is wide at once, and adding it to the baseline is the choice this pins. The compiler count stands alone: it is how
// many C compiler runs have arguments the floor can't see, which is what they read. So does the product input count:
// how many places give a product inputs the floor can't read, none of whose units reuses until a trace reads clean.
// Each names a file by what only the run knows (a program's imports, a fixture's name, what go lists), or is a test's
// stand-in handed its list.
const (
	baselineSiteCount             = 1157
	baselineCompilerSiteCount     = 76
	baselineProductInputSiteCount = 17
	baselineRuledCount            = 19
)

// baselineRows is the sha256 of every row of baseline.json, by its list, package, function and call hash, so a row
// that changes places with another moves a pin as an added one does. A row has the key leave out a start the floor
// can't read, so one that is new, or whose call hash is, needs the accept of the keys seat. A call no one can write so
// the floor reads it is excused in unit_key/wide_packages instead, which only costs runs.
const baselineRows = "b91e67e15528bfdd2dfa85edf716a87aabcd3d47bf4d0c58ecec15acf48e036a"

func TestTheBaselineCountIsPinned(test *testing.T) {
	test.Parallel()
	var file struct {
		Sites             []siteName  `json:"sites"`
		CompilerSites     []siteName  `json:"compilerSites"`
		ProductInputSites []siteName  `json:"productInputSites"`
		Ruled             []ruledSite `json:"ruled"`
	}
	if decodeError := json.Unmarshal(baselineFile, &file); decodeError != nil {
		test.Fatal(decodeError)
	}
	if len(file.ProductInputSites) != baselineProductInputSiteCount {
		test.Errorf(
			"baseline.json holds %d product input sites and the test pins %d: one moves only with the pin",
			len(file.ProductInputSites),
			baselineProductInputSiteCount,
		)
	}
	if len(file.CompilerSites) != baselineCompilerSiteCount {
		test.Errorf(
			"baseline.json holds %d compiler sites and the test pins %d: a compiler site moves only with the pin",
			len(file.CompilerSites),
			baselineCompilerSiteCount,
		)
	}
	if len(file.Sites) != baselineSiteCount {
		test.Errorf(
			"baseline.json holds %d sites and the test pins %d: a change to the residue moves the pin",
			len(file.Sites),
			baselineSiteCount,
		)
	}
	if len(file.Ruled) != baselineRuledCount {
		test.Errorf("baseline.json rules %d sites and the test pins %d", len(file.Ruled), baselineRuledCount)
	}
	rows := sha256.New()
	for _, list := range []struct {
		name  string
		sites []siteName
	}{
		{"sites", file.Sites},
		{"compilerSites", file.CompilerSites},
		{"productInputSites", file.ProductInputSites},
		{"ruled", ruledNames(file.Ruled)},
	} {
		for _, site := range list.sites {
			// Ignored: a hash's Write never fails.
			fmt.Fprintf(rows, "%s\t%s\t%s\t%s\n", list.name, site.Package, site.Function, site.CallHash)
		}
	}
	if held := hex.EncodeToString(rows.Sum(nil)); held != baselineRows {
		test.Errorf(
			"baseline.json's rows are %s and the test pins %s: a new row, or one with a new call hash, needs the "+
				"accept of the keys seat; write the call so the floor reads it, or excuse its package in "+
				"unit_key/wide_packages",
			held,
			baselineRows,
		)
	}
	baseline, baselineError := DefaultBaseline()
	if baselineError != nil {
		test.Fatal(baselineError)
	}
	if baseline.Count() != len(file.Sites) {
		test.Errorf(
			"the baseline shadows %d sites, its file names %d: a site is named twice",
			baseline.Count(),
			len(file.Sites),
		)
	}
	if baseline.CompilerCount() != len(file.CompilerSites) {
		test.Errorf(
			"the baseline shadows %d compiler sites, its file names %d: a compiler site is named twice",
			baseline.CompilerCount(),
			len(file.CompilerSites),
		)
	}
	if baseline.ProductInputCount() != len(file.ProductInputSites) {
		test.Errorf(
			"the baseline shadows %d product input sites, its file names %d: a product input site is named twice",
			baseline.ProductInputCount(),
			len(file.ProductInputSites),
		)
	}
	for _, site := range slices.Concat(file.Sites, file.CompilerSites, file.ProductInputSites) {
		// A call at package level, in a variable's initializer, sits in no function: its name is empty.
		if site.Package == "" || len(site.CallHash) != 64 {
			test.Errorf("a baseline site short its package or its call hash: %+v", site)
		}
	}
	for _, site := range file.Ruled {
		if strings.TrimSpace(site.Why) == "" || len(site.CallHash) != 64 {
			test.Errorf("a ruled site short its why or its call hash: %+v", site)
		}
	}
	byName := func(first siteName, second siteName) int {
		return strings.Compare(
			first.Package+"\x00"+first.Function+"\x00"+first.CallHash,
			second.Package+"\x00"+second.Function+"\x00"+second.CallHash,
		)
	}
	if !slices.IsSortedFunc(file.Sites, byName) || !slices.IsSortedFunc(file.CompilerSites, byName) ||
		!slices.IsSortedFunc(file.ProductInputSites, byName) {
		test.Error("baseline.json's sites aren't in order by package, function and call hash, so a diff can't be read")
	}
}

// ruledNames are ruled sites by their names alone.
func ruledNames(ruled []ruledSite) []siteName {
	names := make([]siteName, 0, len(ruled))
	for _, site := range ruled {
		names = append(names, site.siteName)
	}
	return names
}
