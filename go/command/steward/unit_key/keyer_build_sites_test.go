package unit_key

import (
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// buildSitesTestSource is a test file whose one test builds the tests of the package at target, by `go test -c`.
func buildSitesTestSource(name string, target string) string {
	return "package " + name + "\n\nimport (\n\t\"os/exec\"\n\t\"testing\"\n)\n\n" +
		"func TestBuilds(test *testing.T) {\n\texec.Command(\"go\", \"test\", \"-c\", \"" + target + "\").Run()\n}\n"
}

// buildSitesFiles are the files of a module of three packages: a, whose test builds b's tests though its key holds none
// of b, c, whose test builds nothing, and b, which has no test and no import of a or c. d is a package nothing imports.
func buildSitesFiles() map[string]string {
	return map[string]string{
		"go.mod":      "module " + wholeKeyModule + "\n\ngo 1.21\n",
		"a/a.go":      wholeKeySource("a", "original"),
		"a/a_test.go": buildSitesTestSource("a", "../b"),
		"b/b.go":      wholeKeySource("b", "original"),
		"c/c.go":      wholeKeySource("c", "original"),
		"c/c_test.go": wholeKeyTestSource("c", "original"),
		"d/d.go":      wholeKeySource("d", "original"),
	}
}

// buildSitesRepository is a repository whose one commit holds buildSitesFiles.
func buildSitesRepository(test *testing.T) gate_fixture.Repository {
	test.Helper()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(buildSitesFiles())
	return repository
}

func TestAUnitWhoseTestBuildsAPackageItsKeyDoesNotHoldIsKeyedOnTheWholeTree(test *testing.T) {
	test.Parallel()
	repository := buildSitesRepository(test)
	keyer := wholeKeyOpen(test, repository, Policy{})
	results := wholeKeyResults(test, keyer, wholeKeyShared())
	built, plain := results["a"], results["c"]
	if built.Parts.WholeTree != keyer.Tree().Object() {
		test.Errorf("a builds b's tests, which its key doesn't hold, and its whole tree is %q", built.Parts.WholeTree)
	}
	said := len(built.Wide) == 1 &&
		strings.Contains(built.Wide[0], "a build site") &&
		strings.Contains(built.Wide[0], "it builds b")
	if !said {
		test.Errorf("a's reasons for keying wide are %q, want the one build site, saying what it builds", built.Wide)
	}
	if plain.Parts.WholeTree != "" || len(plain.Wide) != 0 {
		test.Errorf("c builds nothing and is keyed on the whole tree %q (%q)", plain.Parts.WholeTree, plain.Wide)
	}
}

func TestAUnitKeyedOnTheWholeTreeForABuildSiteMovesForAnyChangeAndNoOtherUnitDoes(test *testing.T) {
	test.Parallel()
	policy := Policy{}
	repository := buildSitesRepository(test)
	before := wholeKeyResults(test, wholeKeyOpen(test, repository, policy), wholeKeyShared())
	repository.Commit(map[string]string{"d/d.go": wholeKeySource("d", "edited")})
	after := wholeKeyResults(test, wholeKeyOpen(test, repository, policy), wholeKeyShared())
	readsExpectList(
		test,
		"the packages whose key moved for a file nothing imports",
		wholeKeyMoved(before, after),
		[]string{"a"},
	)
}

func TestAUnitWhoseKeyHoldsWhatItsTestBuildsIsNotKeyedOnTheWholeTree(test *testing.T) {
	test.Parallel()
	policy := Policy{BaseCompilerMap: []byte(`{"version":1,"packages":{"a":["b"]}}`)}
	repository := buildSitesRepository(test)
	before := wholeKeyResults(test, wholeKeyOpen(test, repository, policy), wholeKeyShared())
	if before["a"].Parts.WholeTree != "" || len(before["a"].Wide) != 0 {
		test.Errorf(
			"a declares b as its compiler, so its key holds what its test builds, and it is keyed wide: %q",
			before["a"].Wide,
		)
	}
	repository.Commit(map[string]string{"d/d.go": wholeKeySource("d", "edited")})
	afterUnrelated := wholeKeyResults(test, wholeKeyOpen(test, repository, policy), wholeKeyShared())
	readsExpectList(
		test,
		"the packages whose key moved for a file nothing imports",
		wholeKeyMoved(before, afterUnrelated),
		[]string{},
	)
	repository.Commit(map[string]string{"b/b.go": wholeKeySource("b", "edited")})
	afterBuilt := wholeKeyResults(test, wholeKeyOpen(test, repository, policy), wholeKeyShared())
	readsExpectList(
		test,
		"the packages whose key moved for the package a builds",
		wholeKeyMoved(afterUnrelated, afterBuilt),
		[]string{"a"},
	)
}
