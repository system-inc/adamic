package build_floor

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/unit_key/build_sites"
)

// A baseline file that doesn't parse holds nothing: the error says why, and every site it would have shadowed or ruled
// keys wide, never one shadowed by a file no one can read. The last two files hold a whole row and then a field of the
// wrong type, which JSON decoding reads past, and the row still shadows nothing.
func TestABaselineFileThatDoesntParseHoldsNothing(test *testing.T) {
	test.Parallel()
	hash := strings.Repeat("a", 64)
	site := build_sites.Site{Function: "TestFloor", CallHash: hash}
	for _, content := range []string{
		`{"sites": [`,
		`{"sites": "none"}`,
		``,
		`{"sites": [{"package": "p", "function": "TestFloor", "callHash": "` + hash + `"}], "ruled": 7}`,
		`{"sites": [{"package": "p", "function": "TestFloor", "callHash": "` + hash + `"}], "ruled": [` +
			`{"package": "p", "function": "TestFloor", "callHash": "` + hash + `", "why": 7}]}`,
	} {
		baseline, parseError := ParseBaseline([]byte(content))
		if parseError == nil {
			test.Errorf("%q parsed, want an error", content)
		}
		if baseline.Count() != 0 || baseline.Shadows("p", site) || baseline.Ruling("p", site) != "" {
			test.Errorf("%q: the baseline holds %d sites, shadows %v, rules %q, want none", content, baseline.Count(),
				baseline.Shadows("p", site), baseline.Ruling("p", site))
		}
	}
}

// A baseline's Count is the sites it shadows: a row named twice is one site, and a ruled row is no shadowed site.
func TestABaselinesCountIsTheSitesItShadows(test *testing.T) {
	test.Parallel()
	first := siteName{Package: "p", Function: "TestFirst", CallHash: strings.Repeat("a", 64)}
	second := siteName{Package: "p", Function: "TestSecond", CallHash: strings.Repeat("b", 64)}
	ruledName := siteName{Package: "p", Function: "TestRuled", CallHash: strings.Repeat("c", 64)}
	ruled := ruledSite{siteName: ruledName, Why: "x"}
	baseline := floorBaseline(test, floorBaselineFile(test, []siteName{first, second, first}, []ruledSite{ruled}))
	if baseline.Count() != 2 {
		test.Errorf("the baseline's count is %d, want 2", baseline.Count())
	}
	site := build_sites.Site{Function: ruled.Function, CallHash: ruled.CallHash}
	if baseline.Shadows("p", site) || baseline.Ruling("p", site) != "x" {
		test.Errorf("the ruled site is shadowed %v and ruled %q, want not shadowed and ruled \"x\"",
			baseline.Shadows("p", site), baseline.Ruling("p", site))
	}
}

// The baseline in the tree parses, its count is the number of site rows its file holds (a site named twice is counted
// once, so the count falls short of the rows), and every site and ruled row it holds names a package and a whole call
// hash, a ruled row also its why.
func TestTheDefaultBaselineHoldsEverySiteOfItsFileWhole(test *testing.T) {
	test.Parallel()
	var file struct {
		Sites []siteName  `json:"sites"`
		Ruled []ruledSite `json:"ruled"`
	}
	if decodeError := json.Unmarshal(baselineFile, &file); decodeError != nil {
		test.Fatal(decodeError)
	}
	baseline, parseError := ParseBaseline(baselineFile)
	if parseError != nil {
		test.Fatalf("the baseline file doesn't parse: %v", parseError)
	}
	defaultBaseline, defaultError := DefaultBaseline()
	if defaultError != nil {
		test.Fatalf("the default baseline doesn't parse: %v", defaultError)
	}
	if got := defaultBaseline.Count(); got != len(file.Sites) {
		test.Errorf("the default baseline shadows %d sites, its file holds %d rows: one is named twice",
			got, len(file.Sites))
	}
	for held := range baseline.shadowed {
		if held.Package == "" || len(held.CallHash) != 64 {
			test.Errorf("a baseline site short a field: %+v", held)
		}
	}
	if len(baseline.ruled) != len(file.Ruled) {
		test.Errorf("the baseline rules %d sites, its file holds %d rows: one is named twice, or short a field or "+
			"its why", len(baseline.ruled), len(file.Ruled))
	}
	for held, why := range baseline.ruled {
		if held.Package == "" || held.Function == "" || len(held.CallHash) != 64 || strings.TrimSpace(why) == "" {
			test.Errorf("a ruled baseline site short a field: %+v, why %q", held, why)
		}
	}
}
