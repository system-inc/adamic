package unit_key

import (
	"path/filepath"
	"strings"
	"testing"
)

// modulesTestE is the fixture's unit whose test runs go: it imports nothing outside the standard library, so no module
// is in its closure, and its testdata holds a program that imports the module the tree requires and no package reaches.
const modulesTestE = "example.test/m/e"

// modulesTestRunsGoFiles are the files of the unit e: a test whose body is source, and a program under its testdata
// that imports example.org/unused.
func modulesTestRunsGoFiles(source string) map[string]string {
	return map[string]string{
		"e/e.go": "package e\n",
		"e/e_test.go": "package e\n\nimport (\n\t\"os\"\n\t\"os/exec\"\n\t\"testing\"\n)\n\n" +
			"func TestRuns(test *testing.T) {\n" + source + "}\n",
		"e/testdata/prog/main.go":  "package main\n\nimport _ \"example.org/unused\"\n\nfunc main() {}\n",
		"e/testdata/prog/other.go": "package main\n",
		"e/testdata/run.sh":        "go build ./testdata/prog\n",
	}
}

// newModulesTestRunsGoSetup is the modules fixture with the unit e added to its listing, as go lists a package and its
// tests: the package, its test variant and the generated main of its test binary.
func newModulesTestRunsGoSetup(test *testing.T, source string) modulesTestSetup {
	test.Helper()
	setup := newModulesTestSetup(test, modulesTestRunsGoFiles(source))
	setup.options.extend = func(held *listing, root string) {
		own := &listedModule{Path: modulesTestRoot, Main: true, GoMod: filepath.Join(root, "go.mod")}
		variant := modulesTestE + " [" + modulesTestE + ".test]"
		for _, listed := range []*listedPackage{
			{
				ImportPath: modulesTestE,
				Directory:  filepath.Join(root, "e"),
				GoFiles:    []string{"e.go"},
				Imports:    []string{"fmt"},
				Deps:       []string{"fmt"},
				Module:     own,
			},
			{
				ImportPath:  variant,
				ForTest:     modulesTestE,
				Directory:   filepath.Join(root, "e"),
				GoFiles:     []string{"e.go", "e_test.go"},
				TestGoFiles: []string{"e_test.go"},
				Imports:     []string{"fmt", "os/exec", "testing"},
				Module:      own,
			},
			{
				ImportPath: modulesTestE + ".test",
				Directory:  filepath.Join(root, "e"),
				GoFiles:    []string{"_testmain.go"},
				Deps:       []string{variant, "fmt"},
				Module:     own,
			},
		} {
			held.byName[listed.ImportPath] = listed
			held.ordered = append(held.ordered, listed)
		}
	}
	return setup
}

// modulesTestRunsGoKey is the result of the unit e from a Keyer opened on setup as it stands.
func modulesTestRunsGoKey(test *testing.T, setup modulesTestSetup) Result {
	test.Helper()
	result, keyError := openModulesTestKeyer(test, setup).Key(modulesTestShared(), Unit{Package: modulesTestE})
	if keyError != nil {
		test.Fatal(keyError)
	}
	return result
}

// A unit whose test runs go at run time keys its modules by the module files whole, covered or not: a go command builds
// with modules the unit's closure doesn't reach, which its entries hold none of, so a bump of the module a testdata
// program imports must move its key, with every file of the unit the same. The unit's own entries still say its closure
// reaches no module. The reasons: a `go build` of a program the key reads, whose import is outside the closure; a go
// command whose verb builds no package it names (go mod verify, go list all), which has no import to check at all; a
// script of the tree the floor reads running go. Mutants: Key hands moduleKeyOfRunning no run-time go, so the unit
// keeps its entries; runsGo takes no script or interpreter for running go, red on the script row.
func TestAUnitWhoseTestRunsGoKeysItsModulesWholeAndAModuleBumpMovesIt(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name   string
		source string
		reason string
		// wide is whether the floor also keys the unit on the whole tree, for a site its baseline doesn't hold.
		wide bool
	}{
		{
			"a go build of a program that imports a module outside the closure",
			"\texec.Command(\"go\", \"build\", \"./testdata/prog\").Run()\n",
			"it builds a package its key reads by a declared read, which imports example.org/unused",
			false,
		},
		{
			"go mod verify, whose words after the verb are no package",
			"\texec.Command(\"go\", \"mod\", \"verify\").Run()\n",
			"it runs go mod, which builds with modules the floor can't name",
			false,
		},
		{
			"a script from the tree that runs go",
			"\texec.Command(\"bash\", \"testdata/run.sh\").Run()\n",
			"it runs a program that runs go",
			true,
		},
		{
			"a program whose name the floor can't read",
			"\texec.Command(os.Getenv(\"PROGRAM\")).Run()\n",
			"it runs a program whose name the floor can't read, which could be go",
			true,
		},
	} {
		test.Run(row.name, func(subtest *testing.T) {
			subtest.Parallel()
			setup := newModulesTestRunsGoSetup(subtest, row.source)
			before := modulesTestRunsGoKey(subtest, setup)
			if !strings.Contains(before.ModulesWhole, "its tests run go at run time") ||
				!strings.Contains(before.ModulesWhole, row.reason) {
				subtest.Errorf("the modules of e are keyed whole for %q, want a unit that runs go, saying %q",
					before.ModulesWhole, row.reason)
			}
			bumped := modulesTestBase
			bumped.unused = "v1.1.0"
			after := modulesTestRunsGoKey(subtest, modulesTestBump(setup, bumped))
			if before.Key == after.Key {
				subtest.Error("a bump of a module a go command of e's test builds with left e's key alone")
			}
			if (len(before.Wide) != 0) != row.wide {
				subtest.Errorf("e's reasons for the whole tree are %q, want some: %v", before.Wide, row.wide)
			}
		})
	}
}

// A unit whose tests run no go keeps its entries beside the unit that does: its modules are never keyed whole for a
// program the floor names, whether its arguments are constants or not, since such a program can't run go through its
// arguments, and the same bump leaves the key of a unit that runs git with constant arguments alone. git with an
// argument the floor can't read is the baseline's residue, so its unit keys on the whole tree until the baseline holds
// it, and says so. Mutants: every unit keyed whole; every program with unread arguments taken for go.
func TestAUnitWhoseTestRunsOnlyAnotherProgramKeepsItsEntries(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name   string
		source string
		wide   string
	}{
		{"git with constant arguments", "\texec.Command(\"git\", \"status\").Run()\n", ""},
		{
			"git with arguments the floor can't read",
			"\texec.Command(\"git\", os.Getenv(\"ARGUMENTS\")).Run()\n",
			"git's argument unread (a function result) can't be read",
		},
	} {
		test.Run(row.name, func(subtest *testing.T) {
			subtest.Parallel()
			setup := newModulesTestRunsGoSetup(subtest, row.source)
			before := modulesTestRunsGoKey(subtest, setup)
			if before.ModulesWhole != "" {
				subtest.Errorf("e runs git alone and its modules are keyed whole for %q", before.ModulesWhole)
			}
			if row.wide != "" {
				if len(before.Wide) != 1 || !strings.Contains(before.Wide[0], row.wide) {
					subtest.Errorf("e's reasons for the whole tree are %q, want one saying %q", before.Wide, row.wide)
				}
				return
			}
			bumped := modulesTestBase
			bumped.unused = "v1.1.0"
			after := modulesTestRunsGoKey(subtest, modulesTestBump(setup, bumped))
			if before.Key != after.Key {
				subtest.Error("a bump of a module no closure reaches moved the key of a unit that runs git alone")
			}
		})
	}
}

// A go.mod that replaces a module with an absolute directory is read by no entry, since the graph never reads a
// directory outside the tree: every unit is keyed by the module files whole, and says so. Mutant: ReplacedDirectories
// joins an absolute replacement to its place, so the graph reads the same words as a path inside the tree.
func TestAnAbsoluteLocalReplacementKeysEveryUnitsModulesWhole(test *testing.T) {
	test.Parallel()
	goMod := modulesTestModuleFiles(modulesTestBase)["go.mod"] +
		"\nreplace " + modulesTestDependency + " => /srv/dependency\n"
	setup := newModulesTestSetup(test, map[string]string{"go.mod": goMod})
	results := modulesTestKeys(test, setup)
	modulesTestExpectWhole(test, results, "/srv/dependency, outside the tree")
}
