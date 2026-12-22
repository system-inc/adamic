package recipe_reads

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/product_recipes"
)

// treeOf writes files, by path, under a root of their own.
func treeOf(test *testing.T, files map[string]string) string {
	test.Helper()
	root := test.TempDir()
	for name, text := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if makeError := os.MkdirAll(filepath.Dir(path), 0o755); makeError != nil {
			test.Fatal(makeError)
		}
		if writeError := os.WriteFile(path, []byte(text), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	return root
}

// usedTree is a tree of two packages: lib, whose Archive is a recipe another package's product test asks for, and app,
// whose inputs is a recipe product declares by, asked for by one product test, and by a test that is none.
var usedTree = map[string]string{
	"go/lib/lib.go": "package lib\n\ntype Kept struct{}\n\nfunc (Kept) Archive() string { return recipe() }\n\n" +
		"func recipe() string { return \"\" }\n\nfunc alone() string { return \"\" }\n\n" +
		"func Supply() string { return \"\" }\n",
	"go/app/app_test.go": "package app\n\nimport held \"github.com/system-inc/adamic/go/lib\"\n\n" +
		"func inputs() string { return \"\" }\n\nfunc product() string { return inputs() }\n\n" +
		"func TestProduct_App() { product() }\n\nfunc TestKeyed() { inputs() }\n\n" +
		"func TestProduct_Lib() { var kept held.Kept; kept.Archive() }\n\n" +
		"func TestMain() { held.Supply() }\n",
	"go/app/testdata/a.go": "package broken {",
}

// The product tests that lead to a recipe are found through its helpers, a method and another package. Mutant: a
// package's names followed inside it alone, and lib's recipe has no product test; TestMain's names not followed.
func TestTheProductTestsThatLeadToARecipeAreFound(test *testing.T) {
	test.Parallel()
	found, usageError := UsageOf(treeOf(test, usedTree))
	if usageError != nil {
		test.Fatal(usageError)
	}
	for name, want := range map[string][]string{
		"go/app.inputs": {"go/app TestProduct_App"},
		"go/lib.recipe": {"go/app TestProduct_Lib"},
		"go/lib.alone":  nil,
		"go/lib.Supply": {"go/app TestProduct_App", "go/app TestProduct_Lib"},
	} {
		if tests := found.ProductTests(name); !slices.Equal(tests, want) {
			test.Errorf("%s's product tests are %q, want %q", name, tests, want)
		}
	}
}

// A test runs after every test it waits on, and one that waits on itself is refused. Mutant: a test's waits left out.
func TestATestRunsAfterWhatItWaitsOn(test *testing.T) {
	test.Parallel()
	waits := map[string][]string{"a A": {"b B", "b C"}, "b B": {"b C"}, "x X": {"x X"}}
	waves, wavesError := WavesOf([]string{"a A", "a D"}, waits)
	if wavesError != nil {
		test.Fatal(wavesError)
	}
	want := []Wave{{"a D", "b C"}, {"b B"}, {"a A"}}
	if !slices.EqualFunc(waves, want, func(made Wave, wanted Wave) bool { return slices.Equal(made, wanted) }) {
		test.Errorf("the waves are %q, want %q", waves, want)
	}
	if _, loopError := WavesOf([]string{"x X"}, waits); loopError == nil {
		test.Error("a test that waits on itself made waves")
	}
}

// A recipe is covered only when a build was asked for through it and declares all it was heard to read, and its row is
// then one recipes.json can hold; a file left out is named with its line, and a recipe nothing built is never covered.
// inputs, which has returned when product asks for the build, is answered by product's, and not by one its test asked
// another recipe for. A failed test leaves its recipe with no answer, and a test another platform alone
// builds is said. Mutants: a recipe with no build covered; the undeclared reads left out of the answer; a failed test
// passed over.
func TestARecipeIsCoveredOnlyByABuildThatDeclaresItsReads(test *testing.T) {
	test.Parallel()
	found, usageError := UsageOf(treeOf(test, usedTree))
	if usageError != nil {
		test.Fatal(usageError)
	}
	built := func(asker string, undeclared map[string]string) []*Build {
		return []*Build{{
			Name: "made", Askers: []string{asker, "go/app.TestProduct_App"}, undeclared: undeclared,
			apart:  map[string]string{"go/app/cache.txt": "a cache"},
			before: map[string]string{"go/app/handed.a": "go/app/app_test.go:3"},
		}}
	}
	app := []string{"go/app TestProduct_App"}
	missing := map[string]string{"go/app/a.txt": "go/app/app_test.go:7"}
	for _, row := range []struct {
		name    string
		tests   []string
		ran     Ran
		covered bool
		says    []string
	}{
		{"declared", app, Ran{Builds: built("go/app.product", nil)}, true, []string{
			"go/app inputs: covered: 1 products built", "by way of go/app.product, since",
			"    {\n        \"package\": \"go/app\",\n        \"function\": \"inputs\",\n" +
				"        \"digest\": \"d1\",\n        \"run\": \"J-1234567\"\n    }",
			"1 files read for a cache", "go/app/handed.a, read at go/app/app_test.go:3",
		}},
		{"undeclared", app, Ran{Builds: built("go/app.product", missing)}, false, []string{
			"go/app inputs: not covered: it reads 1 files",
			"go/app/a.txt, read at go/app/app_test.go:7, by 1 products, \"made\" among them",
		}},
		{"built by another", app, Ran{Builds: built("go/lib.recipe", nil)}, false, []string{
			"go/app inputs: not built", "`unrun`",
		}},
		{"no test", nil, Ran{}, false, []string{"no product test leads to it", "`unrun`"}},
		{"failed", []string{"go/app TestProduct_App", "go/app TestProduct_Other"}, Ran{
			Builds: built("go/app.product", nil),
			Failed: map[string]error{"go/app TestProduct_Other": errors.New("exit status 1")},
		}, false, []string{"go/app inputs: no answer", "exit status 1"}},
		{"another platform's", []string{"go/app TestProduct_App", "go/app TestProduct_Other"}, Ran{
			Builds: built("go/app.product", nil),
			Absent: map[string]bool{"go/app TestProduct_Other": true},
		}, true, []string{"go/app inputs: covered", "not run: go/app TestProduct_Other"}},
	} {
		recipe := product_recipes.Recipe{Package: "go/app", Function: "inputs", Digest: "d1"}
		answered, answerError := AnswerFor(recipe, found, row.tests, row.ran, "J-1234567")
		if answerError != nil {
			test.Fatal(answerError)
		}
		said := strings.Join(answered.Lines, "\n")
		if answered.Covered != row.covered {
			test.Errorf("%s: covered is %t, want %t: %s", row.name, answered.Covered, row.covered, said)
		}
		for _, want := range row.says {
			if !strings.Contains(said, want) {
				test.Errorf("%s: the answer doesn't say %q: %s", row.name, want, said)
			}
		}
	}
}

// A control passes only when its build was heard to read the file its recipe leaves out, and says which other way it
// went. Mutant: a control whose build never read its file passes.
func TestAControlPassesOnlyWhenItsReadIsNamed(test *testing.T) {
	test.Parallel()
	one := Control{Product: "made", File: "a.txt"}
	heard := map[string]bool{"a.txt": true}
	for want, builds := range map[string][]*Build{
		"NotBuilt":   {{Name: "other", undeclared: map[string]string{"a.txt": "b.go:1"}}},
		"NeverHeard": {{Name: "made"}},
		"Declared":   {{Name: "made", heard: heard}},
		"Undeclared": {{Name: "made"}, {Name: "made", heard: heard, undeclared: map[string]string{"a.txt": "b.go:1"}}},
	} {
		if said := one.Outcome(builds); said != want {
			test.Errorf("the control came out %s, want %s", said, want)
		}
	}
}

// Every product is built and none found: a process of the kit's knows no cache but the run's own. Mutant: the machine's
// cache left in its environment.
func TestAProductTestKnowsTheRunsCacheAlone(test *testing.T) {
	test.Parallel()
	given := []string{"HOME=/home/a", "ADAMIC_BUILD_CACHE_DIR=/laid", "ADAMIC_BUILD_STORE=http://a", "PWD=/tree"}
	want := []string{"HOME=/home/a", "ADAMIC_BUILD_CACHE_DIR=/made"}
	if got := BuildEnvironment(given, "/made"); !slices.Equal(got, want) {
		test.Errorf("the environment is %q, want %q", got, want)
	}
}

// A row names the job that ran, by the user Loom makes for it, and never one of two. Mutant: the first of two taken.
func TestTheRowNamesTheJobThatRan(test *testing.T) {
	test.Parallel()
	for want, environment := range map[string][]string{
		"J-1234567":        {"USER=loom-job-j-1234567-1", "HOME=/jobs/J-1234567/home", "A=J-12345678"},
		"<this run's job>": {"USER=loom-job-j-1234567-1", "OTHER=J-7654321"},
	} {
		if job := JobName(environment); job != want {
			test.Errorf("%q names the job %s, want %s", environment, job, want)
		}
	}
}
