package recipe_reads

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/product_recipes"
	"github.com/system-inc/adamic/go/command/steward/unit_key/build_floor"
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
// whose inputs is a recipe product declares by, asked for by one product test, by one only another
// platform builds, and by a test that is none.
var usedTree = map[string]string{
	"go/lib/lib.go": "package lib\n\ntype Kept struct{}\n\nfunc (Kept) Archive() string { return recipe() }\n\n" +
		"func recipe() string { return \"\" }\n\nfunc alone() string { return \"\" }\n\n" +
		"func Supply() string { return \"\" }\n",
	"go/app/app_test.go": "package app\n\nimport held \"github.com/system-inc/adamic/go/lib\"\n\n" +
		"func inputs() string { return \"\" }\n\nfunc product() string { return inputs() }\n\n" +
		"func TestProduct_App() { product() }\n\nfunc TestKeyed() { inputs() }\n\n" +
		"func TestProduct_Lib() { var kept held.Kept; kept.Archive() }\n\n" +
		"func TestMain() { held.Supply() }\n",
	"go/app/else_test.go":  "//go:build plan9\n\npackage app\n\nfunc TestProduct_Else() { product() }\n",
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
		"go/app.inputs": {"go/app TestProduct_App", "go/app TestProduct_Else"},
		"go/lib.recipe": {"go/app TestProduct_Lib"},
		"go/lib.alone":  nil,
		"go/lib.Supply": {"go/app TestProduct_App", "go/app TestProduct_Else", "go/app TestProduct_Lib"},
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

// builtBy is a build of the product made, asked for through asker by TestProduct_App, with what it read.
func builtBy(name string, asker string, undeclared map[string]string) *Build {
	return &Build{
		Name:       name,
		Askers:     []string{asker, "go/app.TestProduct_App"},
		undeclared: undeclared,
		apart:      map[string]string{"go/app/cache.txt": "to key a cache this run leaves off"},
	}
}

// builtAfter is builtBy's build of made, whose test read before by then.
func builtAfter(before map[string]string) *Build {
	built := builtBy("made", "go/app.product", nil)
	built.before = before
	return built
}

// A recipe is covered only when a build was asked for through it and declares all it was heard to read, and its answer
// begins with that verdict: then the row to paste, or each file left out with its line. inputs, which has returned when
// product asks for the build, is answered by product's, and not by one its test asked another recipe for. A recipe
// nothing built is settled only by a row under its digest that says why. A failed test leaves its recipe with no
// answer, and a test another platform alone builds is said. Mutants: a recipe with no build covered; the undeclared
// reads left out of the answer; a failed test passed over; a test left out here unsaid.
func TestARecipeIsCoveredOnlyByABuildThatDeclaresItsReads(test *testing.T) {
	test.Parallel()
	found, usageError := UsageOf(treeOf(test, usedTree))
	if usageError != nil {
		test.Fatal(usageError)
	}
	recipe := product_recipes.Recipe{Package: "go/app", Function: "inputs", Digest: "d1"}
	reasoned := product_recipes.CoveredRecipe{Recipe: recipe, Unrun: "It only finds what lib builds."}
	stale := reasoned
	stale.Digest = "d0"
	app := []string{"go/app TestProduct_App"}
	both := []string{"go/app TestProduct_App", "go/app TestProduct_Else"}
	missing := map[string]string{"go/app/a.txt": "go/app/app_test.go:7"}
	for _, row := range []struct {
		name    string
		rows    []product_recipes.CoveredRecipe
		tests   []string
		ran     Ran
		settled bool
		first   string
		says    []string
	}{
		{"declared", nil, app, Ran{Builds: []*Build{builtBy("made", "go/app.product", nil)}}, true,
			"Covered: go/app inputs declares every file it was heard to read.\nIn ", []string{
				firstOfAll, "\"function\": \"inputs\"", "\"run\": \"J-1234567\"",
				"It built the product \"made\"",
				"Answered by what go/app.product built", "Harmless: it also read 1 other file to key a cache",
			}},
		{"declared, over its row", []product_recipes.CoveredRecipe{stale}, app,
			Ran{Builds: []*Build{builtBy("made", "go/app.product", nil)}}, true, "Covered: ",
			[]string{overItsLines}},
		{"the planted program", nil, app, Ran{Builds: []*Build{builtBy(controlProduct, "go/app.product", nil)}}, true,
			"Covered: ", []string{"\"note\": \"" + plantedNote + "\""}},
		{"undeclared", nil, app, Ran{Builds: []*Build{builtBy("made", "go/app.product", missing)}}, false,
			"Not covered: go/app inputs reads 1 file it doesn't declare.",
			[]string{"go/app/a.txt\n        read at go/app/app_test.go:7, for the product \"made\"",
				"reads_lines -write"}},
		{"another product unheld", nil, app, Ran{Builds: []*Build{
			{Name: "made", Askers: []string{"go/app.product"},
				products: map[string]string{"k1": "go/app/app_test.go:9"}},
			{Name: "other", Key: "k1", Flags: []string{"-O2"}},
		}}, false, "Not covered: go/app inputs is built from 1 other product it doesn't hold.",
			[]string{"\"other\"\n        asked for at go/app/app_test.go:9", "1 flag, such as \"-O2\"",
				"build_cache.HoldingProducts"}},
		{"another product held", nil, app, Ran{Builds: []*Build{
			{Name: "made", Askers: []string{"go/app.product"}, Flags: []string{"product other k1"},
				products: map[string]string{"k1": "go/app/app_test.go:9"}},
			{Name: "other", Key: "k1", Flags: []string{"-O2"}},
		}}, true, "Covered: ", nil},
		{"a test that skipped", nil, app, Ran{
			Builds:  []*Build{builtBy("made", "go/app.product", nil)},
			Skipped: map[string]string{"go/app TestProduct_App": "set A=1"},
		}, true, "Covered: ", []string{"\"note\": \"Not heard: go/app TestProduct_App, which skipped: set A=1\""}},
		{"built by another", nil, app, Ran{Builds: []*Build{builtBy("made", "go/lib.recipe", nil)}}, false,
			"Not covered: nothing built go/app inputs here", []string{"`unrun`", "1 product test can lead to it"}},
		{"no test", nil, nil, Ran{}, false, "Not covered: nothing built go/app inputs here",
			[]string{"No product test leads to it."}},
		{"no test, and a reason", []product_recipes.CoveredRecipe{reasoned}, nil, Ran{}, true,
			"Settled by its row: go/app inputs, which nothing built here. It only finds what lib builds.", nil},
		{"a reason for what it was", []product_recipes.CoveredRecipe{stale}, nil, Ran{}, false, "Not covered: ", nil},
		{"failed", nil, both, Ran{
			Builds: []*Build{builtBy("made", "go/app.product", nil)},
			Failed: map[string]error{"go/app TestProduct_Else": errors.New("exit status 1")},
		}, false, "No answer for go/app inputs: ", []string{"exit status 1"}},
		{"another platform's", nil, both, Ran{Builds: []*Build{builtBy("made", "go/app.product", nil)}}, true,
			"Covered: ", []string{"\"note\": \"Not heard: go/app TestProduct_Else, only built on another platform.\""}},
	} {
		answered, answerError := AnswerFor(recipe, row.rows, found, row.tests, row.ran, "J-1234567")
		if answerError != nil {
			test.Fatal(answerError)
		}
		said := strings.Join(answered.Lines, "\n")
		if answered.Settled != row.settled || !strings.HasPrefix(said, row.first) {
			test.Errorf("%s: settled is %t, want %t, and first %q: %s", row.name, answered.Settled, row.settled,
				row.first, said)
		}
		for _, want := range row.says {
			if !strings.Contains(said, want) {
				test.Errorf("%s: the answer doesn't say %q: %s", row.name, want, said)
			}
		}
	}
}

// What a test read before it asked for a build leaves its recipe unsettled until its row says why, with the row to
// paste begun, and each file is explained only by a reason that names it or a folder above it, so one read later is
// asked about again. An edited recipe keeps its reason, said to be checked. A folder at the tree's top explains
// nothing. Mutants: files with no reason settled; the tree's top taken for a reason; a file no reason names taken for
// explained; a reason nobody gave taken for one.
func TestWhatWasReadBeforeABuildIsSettledOnlyByItsRowsReason(test *testing.T) {
	test.Parallel()
	found, usageError := UsageOf(treeOf(test, usedTree))
	if usageError != nil {
		test.Fatal(usageError)
	}
	recipe := product_recipes.Recipe{Package: "go/app", Function: "inputs", Digest: "d1"}
	read := map[string]string{"go/app/handed/a.a": "go/app/app_test.go:3", "go.mod": "go/app/app_test.go:4"}
	const reason = "Read before the build: go/app/handed, go.mod: a flag holds them."
	for _, row := range []struct {
		name, note string
		settled    bool
		says       []string
	}{
		{"no note", "", false, []string{
			"Not settled: go/app inputs declares every file its build was heard to read, but its test read 2 files",
			"go/app/handed/a.a\n        read at go/app/app_test.go:3", overItsLines,
			"\"note\": \"Read before the build: go.mod, go/app/handed/a.a: " + product_recipes.ReasonWanted + "\"",
		}},
		{"both named", reason, true, []string{"Covered: ", "check it still holds", "\"note\": \"" + reason + "\""}},
		{"after another note", "Not heard: it. " + reason, true, []string{"\"note\": \"" + reason + "\""}},
		{"one named", "Read before the build: go.mod: it only finds the root.", false,
			[]string{"its test read 1 file", "Its row says of others: Read before the build: go.mod: it only finds"}},
		{"a name that only begins alike", "Read before the build: go/app/hand, go.mod: a flag holds them.", false,
			[]string{"its test read 1 file"}},
		{"the tree's top", "Read before the build: go, go.mod: a flag holds them.", false,
			[]string{"its test read 1 file"}},
		{"no reason", "Read before the build: go/app/handed, go.mod: ", false, []string{"its test read 2 files"}},
		{"a reason not given", "Read before the build: go/app/handed, go.mod: " + product_recipes.ReasonWanted, false,
			[]string{"its test read 2 files"}},
	} {
		held := product_recipes.CoveredRecipe{Recipe: recipe, Run: "J-7654321", Note: row.note}
		held.Digest = "d0"
		answered, answerError := AnswerFor(recipe, []product_recipes.CoveredRecipe{held}, found,
			[]string{"go/app TestProduct_App"}, Ran{Builds: []*Build{builtAfter(read)}}, "J-1234567")
		if answerError != nil {
			test.Fatal(answerError)
		}
		said := strings.Join(answered.Lines, "\n")
		if answered.Settled != row.settled {
			test.Errorf("%s: settled is %t, want %t: %s", row.name, answered.Settled, row.settled, said)
		}
		for _, want := range row.says {
			if !strings.Contains(said, want) {
				test.Errorf("%s: the answer doesn't say %q: %s", row.name, want, said)
			}
		}
	}
}

// A recipe the floor can't read is settled all the same, and its answer says where it is, whose tests run at every
// merge for it and whom to ask, once for each recipe. A site the baseline shadows is left out, and so is one in another
// function. Mutants: the reruns left unsaid; the units held back left out.
func TestAnAnswerSaysWhatItsRecipeHasTestedAtEveryMerge(test *testing.T) {
	test.Parallel()
	found, usageError := UsageOf(treeOf(test, usedTree))
	if usageError != nil {
		test.Fatal(usageError)
	}
	recipe := product_recipes.Recipe{Package: "go/app", Function: "inputs", Digest: "d1"}
	site := func(function string) []build_floor.Site {
		return []build_floor.Site{
			{Package: modulePath + "go/app", File: "go/app/app_test.go", Line: 5, Function: function},
		}
	}
	for _, row := range []struct {
		name     string
		verdicts map[string]build_floor.Verdict
		want     string
	}{
		{"wide", map[string]build_floor.Verdict{modulePath + "go/app": {Wide: site("inputs")}},
			"go/app/app_test.go:5, so the tests of go/app run at every merge. Ask " + rerunRuledBy},
		{"held", map[string]build_floor.Verdict{modulePath + "go/app": {Held: site("inputs")}},
			"go/app/app_test.go:5, so the tests of go/app run at every merge. Ask " + rerunRuledBy},
		{"two", map[string]build_floor.Verdict{
			modulePath + "go/lib": {Held: site("inputs")}, modulePath + "go/app": {Wide: site("inputs")},
		}, "the tests of 2 packages, go/app among them, run at every merge"},
		{"shadowed", map[string]build_floor.Verdict{modulePath + "go/app": {Shadowed: site("inputs")}}, ""},
		{"another's", map[string]build_floor.Verdict{modulePath + "go/app": {Wide: site("product")}}, ""},
	} {
		answered, answerError := AnswerFor(recipe, nil, found, []string{"go/app TestProduct_App"}, Ran{
			Builds: []*Build{builtBy("made", "go/app.product", nil)},
			Reruns: RerunsOf(row.verdicts),
		}, "J-1234567")
		if answerError != nil {
			test.Fatal(answerError)
		}
		said := strings.Join(answered.Lines, "\n")
		if !answered.Settled || strings.Contains(said, "at every merge") != (row.want != "") ||
			!strings.Contains(said, row.want) {
			test.Errorf("%s: settled is %t, want it settled and saying %q: %s", row.name, answered.Settled, row.want,
				said)
		}
	}
}

// A note is begun with the files themselves, or with the folders they are under once there are many, none inside
// another. Mutant: every file named, however many.
func TestANoteIsBegunWithFewPlaces(test *testing.T) {
	test.Parallel()
	few := []string{"go/b/two.a", "go/a/one.a"}
	many := []string{"dedication/dedication.a", "go/a/notes.txt"}
	for index := range shownPlaces {
		many = append(many, fmt.Sprintf("go/a/deep/%d.a", index), fmt.Sprintf("go/a/deep/er/%d.a", index))
	}
	for _, row := range []struct{ files, want []string }{
		{few, []string{"go/a/one.a", "go/b/two.a"}},
		{many, []string{"dedication/dedication.a", "go/a/deep", "go/a/notes.txt"}},
	} {
		if places := placesOf(row.files); !slices.Equal(places, row.want) {
			test.Errorf("%q are placed by %q, want %q", row.files, places, row.want)
		}
	}
}

// A test's skip is told from its pass by what go says of it, with the reason it gave. Mutants: a skip taken for a
// pass; a skip whose reason is empty taken for one.
func TestASkipIsToldFromAPass(test *testing.T) {
	test.Parallel()
	for output, want := range map[string]string{
		"--- PASS: TestProduct_A (0.00s)\n":                             "",
		"    a_test.go:12: set A: 1\n--- SKIP: TestProduct_A (0.00s)\n": "set A: 1",
		"--- SKIP: TestProduct_A (0.00s)\n":                             "it gave no reason",
		"    a_test.go:12: \n--- SKIP: TestProduct_A (0.00s)\n":         "it gave no reason",
		"    a_test.go:12: b\n--- SKIP: TestProduct_AB (0.00s)\n":       "",
	} {
		if said := SkipSaid(output, "TestProduct_A"); said != want {
			test.Errorf("%q says %q, want %q", output, said, want)
		}
	}
}

// A run's first line is its verdict, one recipe's own or how many of several still need something, and those come
// before the settled. Mutant: the settled said first.
func TestARunsFirstLineIsItsVerdict(test *testing.T) {
	test.Parallel()
	covered := Answer{Settled: true, Lines: []string{"Covered: one", "its row"}}
	missing := Answer{Lines: []string{"Not covered: two"}}
	for _, row := range []struct {
		answers []Answer
		settled bool
		want    []string
	}{
		{[]Answer{covered}, true, []string{"Covered: one", "its row", ""}},
		{[]Answer{covered, covered}, true, []string{"Nothing left to cover: all 2 recipes are settled.", ""}},
		{[]Answer{covered, missing}, false,
			[]string{"Not done: 1 of 2 recipes left to settle, first below.", "", "Not covered: two", "",
				"Covered: one"}},
	} {
		lines, settled := Report(row.answers)
		if settled != row.settled || len(lines) < len(row.want) || !slices.Equal(lines[:len(row.want)], row.want) {
			test.Errorf("the run says %q, settled %t, want it to begin %q, settled %t", lines, settled, row.want,
				row.settled)
		}
	}
}

// A run's last line opens as settled only when every answer is, since that line alone passes it. Mutant: an unsettled
// run said as settled.
func TestARunsLastLineSaysSettledOnlyWhenItIs(test *testing.T) {
	test.Parallel()
	for _, row := range []struct{ settled, unanswered bool }{{true, false}, {false, false}, {false, true}} {
		said := Verdict(row.settled, row.unanswered)
		if strings.HasPrefix(said, product_recipes.SettledVerdict) != row.settled ||
			!strings.HasPrefix(said, "Verdict: ") {
			test.Errorf("settled %t and unanswered %t ends %q", row.settled, row.unanswered, said)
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
	reads := control("reader", "read")
	read := &Build{Name: "read", Key: "k1", Flags: []string{"-O2"}}
	reader := func(flags ...string) *Build {
		return &Build{Name: "reader", Flags: flags, products: map[string]string{"k1": "a.go:1"}}
	}
	for want, builds := range map[string][]*Build{
		"NotBuilt":   {read},
		"NeverHeard": {read, {Name: "reader"}},
		"Unheld":     {read, reader()},
		"Held":       {read, reader("product read k1")},
	} {
		if said := reads.Outcome(builds); said != want {
			test.Errorf("the control of a product read came out %s, want %s", said, want)
		}
	}
}

// control is a control whose product reads another.
func control(product string, other string) Control { return Control{Product: product, Other: other} }

// Every product is built and none found: a process of the kit's knows no cache but the run's own. Mutant: the machine's
// cache left in its environment.
func TestAProductTestKnowsTheRunsCacheAlone(test *testing.T) {
	test.Parallel()
	given := []string{"HOME=/home/a", "ADAMIC_BUILD_CACHE_DIR=/laid", "ADAMIC_BUILD_OUTPUT_DIR=/laid/new", "PWD=/tree"}
	want := []string{"HOME=/home/a", "ADAMIC_BUILD_CACHE_DIR=/made"}
	if got := BuildEnvironment(given, "/made"); !slices.Equal(got, want) {
		test.Errorf("the environment is %q, want %q", got, want)
	}
}

// A row names the job that ran, by the user Loom makes for it, and never one of two. Mutant: the first of two taken.
func TestTheRowNamesTheJobThatRan(test *testing.T) {
	test.Parallel()
	for want, environment := range map[string][]string{
		"J-1234567": {"USER=loom-job-j-1234567-1", "HOME=/jobs/J-1234567/home", "A=J-12345678"},
		unnamedJob:  {"USER=loom-job-j-1234567-1", "OTHER=J-7654321"},
	} {
		if job := JobName(environment); job != want {
			test.Errorf("%q names the job %s, want %s", environment, job, want)
		}
	}
}
