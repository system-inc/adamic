package unit_key

import (
	"slices"
	"strings"
	"testing"
)

// floorPackage is a listed package that isn't a standard one, in the tree's own module when mainModule is true and in
// another module when it is false, with the imports given.
func floorPackage(importPath string, mainModule bool, imports ...string) *listedPackage {
	return &listedPackage{
		ImportPath: importPath,
		Directory:  "/tree/" + importPath,
		Imports:    imports,
		Module:     &listedModule{Path: "example.test/m", Main: mainModule, GoMod: "/tree/go.mod"},
	}
}

// floorSites is what wideSites says of packages under floor, failing the test on an error.
func floorSites(test *testing.T, floor Floor, packages []*listedPackage) []string {
	test.Helper()
	keyer := &Keyer{run: closureTestRunner, moduleKeys: map[string]moduleKeying{}}
	sites, sitesError := keyer.wideSites(floor, packages)
	if sitesError != nil {
		test.Fatal(sitesError)
	}
	return sites
}

func TestAFloorValuesAreTheTextTheKeyHolds(test *testing.T) {
	test.Parallel()
	if FloorNone != "none" || FloorExec != "exec" {
		test.Errorf("the floors are %q and %q, want \"none\" and \"exec\", the text a recorded key was made under",
			FloorNone, FloorExec)
	}
}

func TestAFloorNoneNamesNoSiteWhateverThePackagesImport(test *testing.T) {
	test.Parallel()
	packages := []*listedPackage{
		floorPackage("example.test/m/runner", true, "fmt", "os/exec"),
		floorPackage("example.test/m/other", true, "os/exec"),
	}
	if sites := floorSites(test, FloorNone, packages); sites != nil {
		test.Errorf("sites %v under the none floor, want nil", sites)
	}
	if sites := floorSites(test, FloorNone, nil); sites != nil {
		test.Errorf("sites %v under the none floor of no packages, want nil", sites)
	}
}

func TestAFloorExecNamesAPackageOfTheModuleThatImportsOsExec(test *testing.T) {
	test.Parallel()
	packages := []*listedPackage{
		floorPackage("example.test/m/runner", true, "fmt", "os/exec", "strings"),
	}
	want := []string{"example.test/m/runner imports os/exec"}
	if sites := floorSites(test, FloorExec, packages); !slices.Equal(sites, want) {
		test.Errorf("sites %v, want %v", sites, want)
	}
}

func TestAFloorExecNamesNoSiteWhenNothingImportsOsExec(test *testing.T) {
	test.Parallel()
	cases := []struct {
		name     string
		packages []*listedPackage
	}{
		{"no packages", nil},
		{"packages that import other things", []*listedPackage{
			floorPackage("example.test/m/a", true, "fmt", "os", "os/signal"),
			floorPackage("example.test/m/b", true),
			floorPackage("example.test/m/c", true, "os/exec/internal", "example.test/m/os/exec"),
		}},
		{"a package that reaches os/exec only through what it imports", []*listedPackage{
			{
				ImportPath: "example.test/m/indirect",
				Directory:  "/tree/indirect",
				Imports:    []string{"example.test/m/runner"},
				Deps:       []string{"example.test/m/runner", "os/exec"},
				Module:     &listedModule{Path: "example.test/m", Main: true, GoMod: "/tree/go.mod"},
			},
		}},
	}
	for _, each := range cases {
		test.Run(each.name, func(test *testing.T) {
			test.Parallel()
			if sites := floorSites(test, FloorExec, each.packages); len(sites) != 0 {
				test.Errorf("sites %v, want none", sites)
			}
		})
	}
}

func TestAFloorExecLeavesOutAStandardPackageThatImportsOsExec(test *testing.T) {
	test.Parallel()
	cases := []struct {
		name  string
		build func() *listedPackage
	}{
		{"one with no module, as go lists the standard library", func() *listedPackage {
			return &listedPackage{
				ImportPath: "net/http/cgi",
				Standard:   true,
				Directory:  "/goroot/src/net/http/cgi",
				Imports:    []string{"os/exec"},
			}
		}},
		{"one that names a main module", func() *listedPackage {
			standard := floorPackage("net/http/cgi", true, "os/exec")
			standard.Standard = true
			return standard
		}},
	}
	for _, each := range cases {
		test.Run(each.name, func(test *testing.T) {
			test.Parallel()
			if sites := floorSites(test, FloorExec, []*listedPackage{each.build()}); len(sites) != 0 {
				test.Errorf("sites %v, want none", sites)
			}
		})
	}
}

func TestAFloorExecLeavesOutAPackageOfAnotherModuleThatImportsOsExec(test *testing.T) {
	test.Parallel()
	packages := []*listedPackage{
		{
			ImportPath: "example.org/dependency/runner",
			Directory:  "/cache/example.org/dependency@v1.0.0/runner",
			Imports:    []string{"os/exec"},
			Module: &listedModule{
				Path:  "example.org/dependency",
				Main:  false,
				GoMod: "/cache/example.org/dependency@v1.0.0/go.mod",
			},
		},
	}
	if sites := floorSites(test, FloorExec, packages); len(sites) != 0 {
		test.Errorf("sites %v, want none for a package of a module that isn't the tree's own", sites)
	}
}

func TestAFloorExecLeavesOutAPackageGoListsWithNoModule(test *testing.T) {
	test.Parallel()
	packages := []*listedPackage{
		{ImportPath: "command-line-arguments", Directory: "/tree/scratch", Imports: []string{"os/exec"}},
	}
	if sites := floorSites(test, FloorExec, packages); len(sites) != 0 {
		test.Errorf("sites %v, want none for a package with no module", sites)
	}
}

func TestAFloorExecNamesTheModulesSitesAmongOthersThatAreNot(test *testing.T) {
	test.Parallel()
	packages := []*listedPackage{
		floorPackage("example.test/m/runner", true, "os/exec"),
		{ImportPath: "os/exec", Standard: true, Directory: "/goroot/src/os/exec", Imports: []string{"os/exec"}},
		floorPackage("example.test/m/quiet", true, "fmt"),
		floorPackage("example.org/dependency/runner", false, "os/exec"),
	}
	want := []string{"example.test/m/runner imports os/exec"}
	if sites := floorSites(test, FloorExec, packages); !slices.Equal(sites, want) {
		test.Errorf("sites %v, want %v", sites, want)
	}
}

func TestAFloorExecSortsTheSitesAndNamesEachOnce(test *testing.T) {
	test.Parallel()
	zebra := floorPackage("example.test/m/zebra", true, "os/exec")
	apple := floorPackage("example.test/m/apple", true, "os/exec")
	middle := floorPackage("example.test/m/middle", true, "os/exec")
	// Some packages are in the list twice, and one names os/exec twice in its imports: each site is still named once.
	twice := floorPackage("example.test/m/twice", true, "os/exec", "os/exec")
	packages := []*listedPackage{zebra, apple, twice, middle, apple, twice, zebra}
	want := []string{
		"example.test/m/apple imports os/exec",
		"example.test/m/middle imports os/exec",
		"example.test/m/twice imports os/exec",
		"example.test/m/zebra imports os/exec",
	}
	if sites := floorSites(test, FloorExec, packages); !slices.Equal(sites, want) {
		test.Errorf("sites %v, want %v", sites, want)
	}
}

func TestAFloorOutsideTheClosedSetIsAnErrorNamingIt(test *testing.T) {
	test.Parallel()
	packages := []*listedPackage{floorPackage("example.test/m/runner", true, "os/exec")}
	for _, floor := range []Floor{"everything", "Exec", "NONE", ""} {
		test.Run(string(floor), func(test *testing.T) {
			test.Parallel()
			keyer := &Keyer{run: closureTestRunner, moduleKeys: map[string]moduleKeying{}}
			sites, sitesError := keyer.wideSites(floor, packages)
			if sitesError == nil {
				test.Fatalf("floor %q gave sites %v, want an error", floor, sites)
			}
			if sites != nil {
				test.Errorf("sites %v beside an error, want none", sites)
			}
			if !strings.Contains(sitesError.Error(), `"`+string(floor)+`"`) {
				test.Errorf("error %q doesn't name the floor %q", sitesError, floor)
			}
		})
	}
}
