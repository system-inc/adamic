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

// embeddedSource is emb's one source file: it embeds every Go file beside it, its test file among them, as
// go/internal/apple/generate's sdk.go embeds `*.go`, and with build it also builds other's tests.
func embeddedSource(build bool) string {
	source := "package emb\n\nimport (\n\t\"embed\"\n"
	if build {
		source += "\t\"os/exec\"\n"
	}
	source += ")\n\n//go:embed *.go\nvar Sources embed.FS\n"
	if build {
		source += "\nfunc Build() error {\n\treturn exec.Command(\"go\", \"test\", \"-c\", \"../other\").Run()\n}\n"
	}
	return source
}

// embeddedFiles are the files of a module where emb embeds its own Go files and its test builds other's tests, user
// imports emb, and other has no test.
func embeddedFiles() map[string]string {
	return map[string]string{
		"go.mod":            "module " + wholeKeyModule + "\n\ngo 1.21\n",
		"emb/emb.go":        embeddedSource(false),
		"emb/emb_test.go":   buildSitesTestSource("emb", "../other"),
		"user/user.go":      wholeKeySource("user", "original", wholeKeyModule+"/emb"),
		"user/user_test.go": wholeKeyTestSource("user", "original"),
		"other/other.go":    wholeKeySource("other", "original"),
	}
}

// A package that embeds its own Go files puts its test file in every importer's closure as bytes. The importer's key
// holds the file, so an edit to it moves the key, and the floor doesn't walk it, since no binary but the package's own
// compiles it; the package's own unit, whose binary does, is wide for the test's build. A Go file the package both
// compiles and embeds is walked. Mutants: the embedded files dropped from the key, and the edit to emb_test.go leaves
// user's key; the walk skipping every embedded file, and user misses emb.go's build; the test variants' files left
// out of the compiled ones, and emb's own unit isn't wide.
func TestAnEmbeddedTestFileIsKeyedAndNotWalkedAndACompiledEmbeddedFileIsWalked(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(embeddedFiles())
	before := wholeKeyResults(test, wholeKeyOpen(test, repository, Policy{}), wholeKeyShared())
	user, own := before["user"], before["emb"]
	if len(user.Wide) != 0 || len(user.BuildSites.Shadowed) != 0 {
		test.Errorf(
			"user holds emb_test.go only as bytes emb embeds, and its sites are wide %q and shadowed %v",
			user.Wide,
			user.BuildSites.Shadowed,
		)
	}
	if len(own.Wide) != 1 || !strings.Contains(own.Wide[0], "emb/emb_test.go") {
		test.Errorf(
			"emb's own binary compiles emb_test.go, which builds other's tests, and emb is wide for %q",
			own.Wide,
		)
	}
	repository.Commit(map[string]string{"emb/emb_test.go": buildSitesTestSource("emb", "../other") + "\n// edited\n"})
	edited := wholeKeyResults(test, wholeKeyOpen(test, repository, Policy{}), wholeKeyShared())
	readsExpectList(
		test,
		"the packages whose key moved for an edit to emb_test.go",
		wholeKeyMoved(before, edited),
		[]string{"emb", "user"},
	)
	repository.Commit(map[string]string{"emb/emb.go": embeddedSource(true)})
	built := wholeKeyResults(test, wholeKeyOpen(test, repository, Policy{}), wholeKeyShared())["user"]
	if len(built.Wide) != 1 || !strings.Contains(built.Wide[0], "emb/emb.go") {
		test.Errorf("user's binary compiles emb.go, which builds other's tests, and user is wide for %q", built.Wide)
	}
}

// A package's external test file goes by two names: self embeds `*.go`, which holds self_test.go as a file of self,
// and the test variant self_test [self.test] compiles it as a file of self_test. Whether a file is compiled is asked
// by its path, so self's own unit walks self_test.go and is wide for its build of other's tests. Mutant: asked by the
// name by package, so self_test.go is embedded under one name and compiled under another, and self isn't wide.
func TestAnExternalTestFileItsPackageEmbedsIsWalkedInItsOwnUnit(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(map[string]string{
		"go.mod":            "module " + wholeKeyModule + "\n\ngo 1.21\n",
		"self/self.go":      "package self\n\nimport \"embed\"\n\n//go:embed *.go\nvar Sources embed.FS\n",
		"self/self_test.go": buildSitesTestSource("self_test", "../other"),
		"other/other.go":    wholeKeySource("other", "original"),
	})
	self := wholeKeyResults(test, wholeKeyOpen(test, repository, Policy{}), wholeKeyShared())["self"]
	if len(self.Wide) != 1 || !strings.Contains(self.Wide[0], "self/self_test.go") {
		test.Errorf(
			"self's binary compiles self_test.go, which builds other's tests, and self is wide for %q",
			self.Wide,
		)
	}
}

// A dependency's own test file sits in every importer's closure as bytes the go command reads, so an edit to it moves
// the importer's key, and the floor doesn't walk it: no binary but the dependency's own compiles it, and the
// dependency's own unit, whose binary does, is wide for its build. Mutant: the held test files walked, and user is wide
// for a build only dep's own tests make.
func TestADependencysTestFileIsKeyedAndNotWalkedInItsImporter(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(map[string]string{
		"go.mod":            "module " + wholeKeyModule + "\n\ngo 1.21\n",
		"dep/dep.go":        wholeKeySource("dep", "original"),
		"dep/dep_test.go":   buildSitesTestSource("dep", "../other"),
		"user/user.go":      wholeKeySource("user", "original", wholeKeyModule+"/dep"),
		"user/user_test.go": wholeKeyTestSource("user", "original"),
		"other/other.go":    wholeKeySource("other", "original"),
	})
	before := wholeKeyResults(test, wholeKeyOpen(test, repository, Policy{}), wholeKeyShared())
	if user := before["user"]; len(user.Wide) != 0 || len(user.BuildSites.Shadowed) != 0 {
		test.Errorf("user holds dep_test.go only as bytes, and its sites are wide %q and shadowed %v", user.Wide,
			user.BuildSites.Shadowed)
	}
	if own := before["dep"]; len(own.Wide) != 1 || !strings.Contains(own.Wide[0], "dep/dep_test.go") {
		test.Errorf("dep's own binary compiles dep_test.go, which builds other's tests, and dep is wide for %q",
			own.Wide)
	}
	repository.Commit(map[string]string{"dep/dep_test.go": buildSitesTestSource("dep", "../other") + "\n// edited\n"})
	edited := wholeKeyResults(test, wholeKeyOpen(test, repository, Policy{}), wholeKeyShared())
	readsExpectList(
		test,
		"the packages whose key moved for an edit to dep_test.go",
		wholeKeyMoved(before, edited),
		[]string{"dep", "user"},
	)
}

// A dependency's external test file, the package dep_test beside it, is held by bytes in every importer's closure too:
// the go command reads its package clause as it reads the others'. Mutant: the external test files left out of the held
// ones, and an edit to dep_x_test.go leaves user's key.
func TestADependencysExternalTestFileMovesItsImportersKey(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	external := "package dep_test\n\nimport \"testing\"\n\nfunc TestExternal(test *testing.T) {}\n"
	repository.Commit(map[string]string{
		"go.mod":            "module " + wholeKeyModule + "\n\ngo 1.21\n",
		"dep/dep.go":        wholeKeySource("dep", "original"),
		"dep/dep_x_test.go": external,
		"user/user.go":      wholeKeySource("user", "original", wholeKeyModule+"/dep"),
		"user/user_test.go": wholeKeyTestSource("user", "original"),
	})
	before := wholeKeyResults(test, wholeKeyOpen(test, repository, Policy{}), wholeKeyShared())
	repository.Commit(map[string]string{"dep/dep_x_test.go": external + "\n// edited\n"})
	edited := wholeKeyResults(test, wholeKeyOpen(test, repository, Policy{}), wholeKeyShared())
	readsExpectList(
		test,
		"the packages whose key moved for an edit to dep_x_test.go",
		wholeKeyMoved(before, edited),
		[]string{"dep", "user"},
	)
}
