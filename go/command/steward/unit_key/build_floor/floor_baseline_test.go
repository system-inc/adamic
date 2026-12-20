package build_floor

import (
	"encoding/json"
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

	row := ruledSite{siteName: name, Why: "no test reaches it", ListedPackages: &[]string{}}
	ruled := floorBaseline(test, floorBaselineFile(test, nil, []ruledSite{row}))
	verdict := New(checkout, ruled).Judge(unit)
	assertFloorWide(test, verdict, source)
	assertFloorLists(test, verdict, 1, nil, nil)
	assertFloorSite(test, verdict.Shadowed[0], floorSiteAt(test, source, "LBuild", "exec.Command"))
	if wantWhy := unruled.Wide[0].Why + "; ruled by hand: no test reaches it"; verdict.Shadowed[0].Why != wantWhy {
		test.Errorf("the ruled site's why is %q, want %q", verdict.Shadowed[0].Why, wantWhy)
	}

	other := siteName{Package: name.Package, Function: name.Function, CallHash: strings.Repeat("0", 64)}
	otherRow := ruledSite{siteName: other, Why: "no test reaches it", ListedPackages: &[]string{}}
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
				{siteName: floorSiteName(unruled.Wide[0]), Why: row.why, ListedPackages: &[]string{}},
			}))
			verdict := New(checkout, ruled).Judge(unit)
			assertFloorWide(test, verdict, row.source, row.wide)
			assertFloorLists(test, verdict, 0, nil, nil)
		})
	}
}

// A ruled row shadows its site only while every package it says the site's listing reads is held: the unit's own, a
// package of its closure, or a package of a declared compiler's closure. A row naming a package neither holds keys the
// unit wide and names the package, and so does a row that names no list at all, since its why's claim can't be checked.
func TestARuledRowShadowsOnlyWhileTheUnitHoldsWhatItsListingReads(test *testing.T) {
	test.Parallel()
	source := floorTestSource(`exec.Command("go", "test", "-c", "../b").Run() // LBuild`)
	checkout := floorCheckout(test, floorFiles(source, map[string]string{"b/b.go": "package b\n"}))
	unit := floorUnit(nil)
	unit.Packages = []string{floorPackage, floorModule + "/closure", floorModule + "/compiler/reached"}
	siteWhy := "it builds b, a package's tests its key doesn't hold (b/b.go isn't read)"
	name := floorSiteName(New(checkout, floorBaseline(test, `{}`)).Judge(unit).Wide[0])
	for _, row := range []struct {
		name     string
		listed   *[]string
		wideWhys []string
	}{
		{name: "an empty list", listed: &[]string{}},
		{name: "every package held", listed: &[]string{floorPackage, floorModule + "/compiler/reached"}},
		{
			name:     "a package neither holds",
			listed:   &[]string{floorModule + "/closure", floorModule + "/archive"},
			wideWhys: []string{"ruled by hand, but", "its listing reads " + floorModule + "/archive, which neither"},
		},
		{
			name:     "no list",
			wideWhys: []string{"ruled by hand, but", "doesn't name the packages its listing reads"},
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			ruled := floorBaseline(test, floorBaselineFile(test, nil, []ruledSite{
				{siteName: name, Why: "the listing reads only what the key holds", ListedPackages: row.listed},
			}))
			verdict := New(checkout, ruled).Judge(unit)
			if len(row.wideWhys) == 0 {
				assertFloorWide(test, verdict, source)
				assertFloorLists(test, verdict, 1, nil, nil)
				return
			}
			assertFloorWide(test, verdict, source, floorWideWant{
				marker:   "LBuild",
				call:     "exec.Command",
				whyParts: append([]string{siteWhy}, row.wideWhys...),
			})
			assertFloorLists(test, verdict, 0, nil, nil)
			if strings.Contains(verdict.Wide[0].Why, floorModule+"/closure") {
				test.Errorf("the wide site's why %q names a package the unit holds", verdict.Wide[0].Why)
			}
		})
	}
}

// A named tool whose arguments the floor can't read is unread, never covered by its name: an argument with no constant,
// a constant tail under a base the floor can't read, a response file whose words it never reads, or a directory it
// can't place could hand the tool any path of the tree. Each keys wide until the baseline holds it, in its class: a C
// compiler's site in compilerSites, every other in sites, and a site held in the other class's list keys wide. Mutants:
// the unread arguments covered as before, and every row stays covered; a response file read as a word, and its row
// stays covered; the class ignored, so a site in the other list is shadowed.
func TestANamedToolWithArgumentsTheFloorCantReadIsResidueInItsClass(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name       string
		statements []string
		why        string
		compiler   bool
	}{
		{
			"an argument with no constant",
			[]string{`exec.Command("git", "-C", os.Getenv("REPOSITORY"), "status").Run() // LTool`},
			`git's argument unread (a function result) can't be read`,
			false,
		},
		{
			"a constant tail under a base the floor can't read",
			[]string{`exec.Command("clang", "-c", filepath.Join(os.Getenv("SOURCES"), "x.c")).Run() // LTool`},
			`clang's argument …/x.c sits under a base the floor can't read`,
			true,
		},
		{
			"a response file",
			[]string{`exec.Command("clang", "@flags.txt", "x.c").Run() // LTool`},
			`clang's argument "@flags.txt" names a response file whose words the floor can't read`,
			true,
		},
		{
			"a directory the floor can't place",
			[]string{
				`command := exec.Command("gcc", "-c", "x.c") // LTool`,
				`command.Dir = os.Getenv("SOURCES")`,
				`command.Run()`,
			},
			`gcc runs in unread`,
			true,
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			source := floorTestSource(row.statements...)
			checkout := floorCheckout(test, floorFiles(source, nil))
			unit := floorUnit(nil)
			want := floorWideWant{
				marker:   "LTool",
				call:     "exec.Command",
				whyParts: []string{row.why, "a site the floor can't read that its baseline doesn't hold"},
			}
			unheld := New(checkout, floorBaseline(test, `{}`)).Judge(unit)
			assertFloorWide(test, unheld, source, want)
			name := floorSiteName(unheld.Wide[0])
			own, other := "sites", "compilerSites"
			if row.compiler {
				own, other = other, own
			}
			inClass := New(checkout, floorBaseline(test, floorClassFile(test, own, name))).Judge(unit)
			assertFloorWide(test, inClass, source)
			assertFloorLists(test, inClass, 1, nil, nil)
			inOther := New(checkout, floorBaseline(test, floorClassFile(test, other, name))).Judge(unit)
			assertFloorWide(test, inOther, source, want)
			assertFloorLists(test, inOther, 0, nil, nil)
		})
	}
}

// floorClassFile is the content of a baseline file holding one site in the list named list: sites or compilerSites.
func floorClassFile(test *testing.T, list string, name siteName) string {
	test.Helper()
	content, marshalError := json.Marshal(map[string][]siteName{list: {name}})
	if marshalError != nil {
		test.Fatal(marshalError)
	}
	return string(content)
}

// A C compiler's site is in the compiler class by its program alone: a clang run the walker itself can't read, its
// arguments a method's parameter, shadows only from compilerSites and keys wide from sites, so the compiler count holds
// every compiler run the floor can't see. Mutant: the class keyed by the walker's reading too, and the site sits in
// sites.
func TestACompilerSiteTheWalkerCantReadIsInTheCompilerClass(test *testing.T) {
	test.Parallel()
	source := "package a\n\n" + floorImports + "\ntype runner struct{}\n\n" +
		"func (runner) compile(arguments ...string) {\n\texec.Command(\"clang\", arguments...).Run() // LTool\n}\n"
	checkout := floorCheckout(test, floorFiles(source, nil))
	unit := floorUnit(nil)
	want := floorWideWant{
		marker:   "LTool",
		call:     "exec.Command",
		function: "runner.compile",
		whyParts: []string{"unread: ", "a site the floor can't read that its baseline doesn't hold"},
	}
	unheld := New(checkout, floorBaseline(test, `{}`)).Judge(unit)
	assertFloorWide(test, unheld, source, want)
	name := floorSiteName(unheld.Wide[0])
	inClass := New(checkout, floorBaseline(test, floorClassFile(test, "compilerSites", name))).Judge(unit)
	assertFloorWide(test, inClass, source)
	assertFloorLists(test, inClass, 1, nil, nil)
	inSites := New(checkout, floorBaseline(test, floorClassFile(test, "sites", name))).Judge(unit)
	assertFloorWide(test, inSites, source, want)
	assertFloorLists(test, inSites, 0, nil, nil)
}
