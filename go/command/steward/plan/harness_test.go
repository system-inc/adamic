package plan

import (
	"maps"
	"slices"
	"testing"
)

// harnessBase is a base holding a fixture, a fixture the change moves out, the meter's report and its owners.
var harnessBase = map[string]string{
	"go.mod": goModule,
	"go/tests/typescript/fixtures/objects.ts": "console.log(1);\n",
	"go/tests/typescript/fixtures/leaving.ts": "console.log(2);\n",
	"go/progress/meter/report.py":             "print(1)\n",
	"go/progress/meter/owners.json":           "{}\n",
	"go/progress/meter/runs/r1/report.json":   "{}\n",
}

// The harness check names each path of test harness a change with no mutant evidence touches, a moved fixture's old
// path among them, and nothing that isn't harness: not a Go test or a test's data under the fixtures, not the
// meter's .gitignore or a record a run writes, while a record under a run's validation/ and one of an extension the
// meter doesn't write are harness. The same change with a mutant's file beside it passes. Mutants: a rename read by
// its new path alone, and leaving.ts goes unnamed; the meter's records read as harness; evidence ignored.
func TestHarnessNamesEachHarnessPathOfAChangeWithoutMutantEvidence(test *testing.T) {
	test.Parallel()
	changed := map[string]string{
		"go/tests/typescript/fixtures/objects.ts":                "console.log(3);\n",
		"go/tests/typescript/fixtures/objects_test.go":           "package fixtures\n",
		"go/tests/typescript/fixtures/testdata/expected.json":    "{}\n",
		"go/progress/meter/report.py":                            "print(2)\n",
		"go/progress/meter/.gitignore":                           "runs/**/census.jsonl\n",
		"go/progress/meter/runs/r1/report.json":                  "{\"run\": 1}\n",
		"go/progress/meter/runs/r2/main/census.log.gz":           "census\n",
		"go/progress/meter/runs/r2/validation/report-input.json": "{}\n",
		"go/progress/meter/runs/r2/unknown.bin":                  "bytes\n",
		"elsewhere/leaving.ts":                                   "console.log(2);\n",
		"go/tests/typescript/fixtures/objects/nested/deeper.ts":  "console.log(4);\n",
	}
	made := newFixture(test)
	base := made.commit(harnessBase)
	candidate := made.commit(changed, "go/tests/typescript/fixtures/leaving.ts")
	found, checkError := checkHarness(made.judged(base, candidate))
	if checkError != nil {
		test.Fatal(checkError)
	}
	want := []string{
		"go/progress/meter/report.py HarnessWithoutMutant",
		"go/progress/meter/runs/r2/unknown.bin HarnessWithoutMutant",
		"go/progress/meter/runs/r2/validation/report-input.json HarnessWithoutMutant",
		"go/tests/typescript/fixtures/leaving.ts HarnessWithoutMutant",
		"go/tests/typescript/fixtures/objects.ts HarnessWithoutMutant",
		"go/tests/typescript/fixtures/objects/nested/deeper.ts HarnessWithoutMutant",
	}
	if got := places(found.reds); !slices.Equal(got, want) {
		test.Errorf("harness found %v, want %v", got, want)
	}

	made.git("checkout", "--quiet", "--detach", base)
	changed["go/progress/meter/objects-mutants.md"] = "objects.ts undone: TestFixtures/objects goes red\n"
	vouched := made.commit(changed, "go/tests/typescript/fixtures/leaving.ts")
	found, checkError = checkHarness(made.judged(base, vouched))
	if checkError != nil || len(found.reds) != 0 {
		test.Errorf("the change with its mutant's file found %v (%v), want nothing", places(found.reds), checkError)
	}
}

// A path never vouches for itself: a harness file named for mutants, a test's input under a mutants folder, is red
// alone, and passes beside another harness file it vouches for, or beside a mutant's file outside the harness.
// Mutant: evidence vouches for any harness path, itself included, and the lone file passes.
func TestHarnessFileNamedForMutantsNeverVouchesForItself(test *testing.T) {
	test.Parallel()
	alone := "go/tests/typescript/fixtures/report-mutants/input.ts"
	for _, each := range []struct {
		files map[string]string
		want  []string
	}{
		{map[string]string{alone: "1;\n"}, []string{alone + " HarnessWithoutMutant"}},
		{map[string]string{alone: "1;\n", "go/tests/typescript/fixtures/objects.ts": "2;\n"}, nil},
		{map[string]string{alone: "1;\n", "go/compiler/lower/input.mutants.md": "red\n"}, nil},
	} {
		made := newFixture(test)
		base := made.commit(harnessBase)
		candidate := made.commit(each.files)
		found, checkError := checkHarness(made.judged(base, candidate))
		if checkError != nil {
			test.Fatal(checkError)
		}
		if got := places(found.reds); !slices.Equal(got, each.want) {
			test.Errorf("%v found %v, want %v", slices.Sorted(maps.Keys(each.files)), got, each.want)
		}
	}
}
