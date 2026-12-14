package build_floor

import (
	"strings"
	"testing"
)

// floorSiteName is the name the baseline gives a site a verdict says: its package, function and call hash.
func floorSiteName(site Site) siteName {
	return siteName{Package: site.Package, Function: site.Function, CallHash: site.CallHash}
}

// A site the floor can't read keys wide unless the baseline holds it by package, function and call hash, and then it is
// shadowed and keys nothing: today's residue is shadowed, a new one is wide from the day it lands. A site the walker
// reads whole is wide whatever the baseline's sites say.
func TestABaselineShadowsOnlyTheUnreadSitesItHolds(test *testing.T) {
	test.Parallel()
	unreadSource := floorTestSource(`exec.Command(os.Getenv("TOOL")).Run() // LTool`)
	unreadCheckout := floorCheckout(test, floorFiles(unreadSource, nil))
	unit := floorUnit(nil)
	unreadWant := floorWideWant{
		marker:   "LTool",
		call:     "exec.Command",
		whyParts: []string{"unread: the program is a function result", "baseline doesn't hold"},
	}

	empty := New(unreadCheckout, floorBaseline(test, `{}`)).Judge(unit)
	assertFloorWide(test, empty, unreadSource, unreadWant)
	assertFloorLists(test, empty, 0, nil, nil)
	name := floorSiteName(empty.Wide[0])

	holding := floorBaseline(test, floorBaselineFile(test, []siteName{name}, nil))
	shadowed := New(unreadCheckout, holding).Judge(unit)
	assertFloorWide(test, shadowed, unreadSource)
	assertFloorLists(test, shadowed, 1, nil, nil)
	assertFloorSite(test, shadowed.Shadowed[0], floorSiteAt(test, unreadSource, "LTool", "exec.Command"),
		"unread: the program is a function result")
	if shadowed.Shadowed[0].CallHash != name.CallHash || strings.Contains(shadowed.Shadowed[0].Why, "baseline") {
		test.Errorf("the shadowed site %+v keeps its call hash and says nothing of the baseline", shadowed.Shadowed[0])
	}

	// A row that differs from the site in the package, the function or the call hash holds another site.
	for _, other := range []siteName{
		{Package: floorModule + "/other", Function: name.Function, CallHash: name.CallHash},
		{Package: name.Package, Function: "TestOther", CallHash: name.CallHash},
		{Package: name.Package, Function: name.Function, CallHash: strings.Repeat("0", 64)},
	} {
		unheld := floorBaseline(test, floorBaselineFile(test, []siteName{other}, nil))
		verdict := New(unreadCheckout, unheld).Judge(unit)
		assertFloorWide(test, verdict, unreadSource, unreadWant)
		assertFloorLists(test, verdict, 0, nil, nil)
	}

	readSource := floorTestSource(`exec.Command("go", "test", "-c", "../b").Run() // LBuild`)
	readCheckout := floorCheckout(test, floorFiles(readSource, map[string]string{"b/b.go": "package b\n"}))
	readWant := floorWideWant{
		marker:   "LBuild",
		call:     "exec.Command",
		whyParts: []string{"it builds b, a package's tests its key doesn't hold (b/b.go isn't read)"},
	}
	read := New(readCheckout, floorBaseline(test, `{}`)).Judge(unit)
	assertFloorWide(test, read, readSource, readWant)
	readName := floorSiteName(read.Wide[0])
	readHeld := New(readCheckout, floorBaseline(test, floorBaselineFile(test, []siteName{readName}, nil))).Judge(unit)
	assertFloorWide(test, readHeld, readSource, readWant)
	assertFloorLists(test, readHeld, 0, nil, nil)
}

// A ruled row shadows even a site the walker reads whole, and says why: the site's own why, then "ruled by hand" and
// the row's why. A row for another site rules nothing.
func TestARuledRowShadowsEvenASiteReadWholeAndSaysWhy(test *testing.T) {
	test.Parallel()
	source := floorTestSource(`exec.Command("go", "test", "-c", "../b").Run() // LBuild`)
	checkout := floorCheckout(test, floorFiles(source, map[string]string{"b/b.go": "package b\n"}))
	unit := floorUnit(nil)
	want := floorWideWant{
		marker:   "LBuild",
		call:     "exec.Command",
		whyParts: []string{"it builds b, a package's tests its key doesn't hold (b/b.go isn't read)"},
	}

	unruled := New(checkout, floorBaseline(test, `{}`)).Judge(unit)
	assertFloorWide(test, unruled, source, want)
	name := floorSiteName(unruled.Wide[0])

	ruled := floorBaseline(test, floorBaselineFile(test, nil, []ruledSite{{siteName: name, Why: "no test reaches it"}}))
	verdict := New(checkout, ruled).Judge(unit)
	assertFloorWide(test, verdict, source)
	assertFloorLists(test, verdict, 1, nil, nil)
	assertFloorSite(test, verdict.Shadowed[0], floorSiteAt(test, source, "LBuild", "exec.Command"))
	if wantWhy := unruled.Wide[0].Why + "; ruled by hand: no test reaches it"; verdict.Shadowed[0].Why != wantWhy {
		test.Errorf("the ruled site's why is %q, want %q", verdict.Shadowed[0].Why, wantWhy)
	}

	other := siteName{Package: name.Package, Function: name.Function, CallHash: strings.Repeat("0", 64)}
	otherRow := ruledSite{siteName: other, Why: "no test reaches it"}
	unheld := floorBaseline(test, floorBaselineFile(test, nil, []ruledSite{otherRow}))
	notRuled := New(checkout, unheld).Judge(unit)
	assertFloorWide(test, notRuled, source, want)
	assertFloorLists(test, notRuled, 0, nil, nil)
}

// A ruled row rules a site only with its why and its function: a row whose why is empty or only blank rules nothing,
// and so does a row without a function, which would otherwise rule every site outside a function. The site keys wide.
func TestARuledRowShortItsWhyOrItsFunctionRulesNothing(test *testing.T) {
	test.Parallel()
	inFunction := floorTestSource(`exec.Command("go", "test", "-c", "../b").Run() // LBuild`)
	atPackageLevel := "package a\n\n" + floorImports +
		"\nvar floorCommand = exec.Command(\"go\", \"build\", \"../b\") // LCommand\n"
	inFunctionWant := floorWideWant{
		marker:   "LBuild",
		call:     "exec.Command",
		whyParts: []string{"it builds b, a package's tests its key doesn't hold (b/b.go isn't read)"},
	}
	atPackageLevelWant := floorWideWant{
		marker:          "LCommand",
		call:            "exec.Command",
		outsideFunction: true,
		whyParts:        []string{"unread: the directory isn't read"},
	}
	for _, row := range []struct {
		name   string
		source string
		why    string
		wide   floorWideWant
	}{
		{name: "an empty why", source: inFunction, why: "", wide: inFunctionWant},
		{name: "a blank why", source: inFunction, why: " \t", wide: inFunctionWant},
		{name: "no function", source: atPackageLevel, why: "by hand", wide: atPackageLevelWant},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			checkout := floorCheckout(test, floorFiles(row.source, map[string]string{"b/b.go": "package b\n"}))
			unit := floorUnit(nil)
			unruled := New(checkout, floorBaseline(test, `{}`)).Judge(unit)
			assertFloorWide(test, unruled, row.source, row.wide)
			ruled := floorBaseline(test, floorBaselineFile(test, nil, []ruledSite{
				{siteName: floorSiteName(unruled.Wide[0]), Why: row.why},
			}))
			verdict := New(checkout, ruled).Judge(unit)
			assertFloorWide(test, verdict, row.source, row.wide)
			assertFloorLists(test, verdict, 0, nil, nil)
		})
	}
}
