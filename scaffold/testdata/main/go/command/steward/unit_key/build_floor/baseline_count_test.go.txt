package build_floor

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// baselineSiteCount, baselineCompilerSiteCount and baselineRuledCount are how many sites baseline.json holds in each
// list. A change to the baseline changes them here in the same commit, so the residue of sites the floor can't read
// never grows or shrinks without a reviewer reading the number move: a new site is wide at once, and adding it to the
// baseline is the choice this pins. The compiler count stands alone: it is how many C compiler runs have arguments the
// floor can't see, which is what they read.
const (
	baselineSiteCount         = 1166
	baselineCompilerSiteCount = 76
	baselineRuledCount        = 20
)

func TestTheBaselineCountIsPinned(test *testing.T) {
	test.Parallel()
	var file struct {
		Sites         []siteName  `json:"sites"`
		CompilerSites []siteName  `json:"compilerSites"`
		Ruled         []ruledSite `json:"ruled"`
	}
	if decodeError := json.Unmarshal(baselineFile, &file); decodeError != nil {
		test.Fatal(decodeError)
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
	for _, site := range slices.Concat(file.Sites, file.CompilerSites) {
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
	if !slices.IsSortedFunc(file.Sites, byName) || !slices.IsSortedFunc(file.CompilerSites, byName) {
		test.Error("baseline.json's sites aren't in order by package, function and call hash, so a diff can't be read")
	}
}
