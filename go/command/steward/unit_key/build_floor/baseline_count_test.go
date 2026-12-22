package build_floor

import (
	"encoding/json"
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
// Most of those declare compiler_inputs.Lowering(), a list generated from what go links, which the walker reads as a
// function's result. Written out at each site it would be a copy nothing holds to go's own list, so they stay unread
// here until the walker reads that call.
const (
	baselineSiteCount             = 1170
	baselineCompilerSiteCount     = 76
	baselineProductInputSiteCount = 38
	baselineRuledCount            = 20
)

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
