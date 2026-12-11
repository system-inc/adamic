package plan

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/internal/compiler_census"
)

// The door's fast check runs Plan's checks but gofmt, which the door runs itself, each timed, and names every red on
// its check's line: here an uncovered path, with an unformatted file gofmt would have named left alone. Mutant: gofmt
// kept among the door's checks, and a gofmt red and its seconds appear.
func TestTheFastCheckIsPlansChecksButGofmt(test *testing.T) {
	test.Parallel()
	made, _ := compilerFixture(test)
	base := made.commit(map[string]string{compiler_census.MapPath: encodedMap(test, derivedMap(test, made))})
	candidate := made.commit(map[string]string{
		"imports/unformatted.go": "package imports\n\nfunc   Unformatted() {\n}\n",
		"stray.txt":              "stray\n",
	})
	checked, checkError := FastCheck(made.root, made.change(base, candidate))
	if checkError != nil {
		test.Fatal(checkError)
	}
	if len(checked.Reds) != 1 || !strings.HasPrefix(checked.Reds[0], "coverage: stray.txt: ") ||
		!strings.HasSuffix(checked.Reds[0], "(Uncovered)") {
		test.Errorf("the fast check's reds are %q, want coverage's on stray.txt alone", checked.Reds)
	}
	if len(checked.Unrun) != 0 || checked.Refusal() != "" {
		test.Errorf("checks couldn't run: %q", checked.Unrun)
	}
	var want []string
	for _, each := range checks {
		if each.name != fastCheckLeftOut {
			want = append(want, each.name)
		}
	}
	if got := slices.Sorted(maps.Keys(checked.Seconds)); !slices.Equal(got, slices.Sorted(slices.Values(want))) {
		test.Errorf("the fast check timed %q, want %q", got, want)
	}
}

// A base policy that doesn't parse keeps the checks that read it from judging, so the fast check says each, in Plan's
// words, and its refusal is Plan's, never a red of the change's. Mutant: a check that couldn't run is dropped, and the
// fast check reads as passing.
func TestTheFastCheckSaysEachCheckThatCouldntRun(test *testing.T) {
	test.Parallel()
	made, _ := compilerFixture(test)
	base := made.commit(map[string]string{
		compiler_census.MapPath:                   encodedMap(test, derivedMap(test, made)),
		"go/command/steward/policy/executors.txt": "mode sideways\n",
	})
	candidate := made.commit(map[string]string{
		"clean/clean.go": "package clean\n\n// Clean is clean.\nconst Clean = 1\n",
	})
	checked, checkError := FastCheck(made.root, made.change(base, candidate))
	if checkError != nil {
		test.Fatal(checkError)
	}
	if !slices.ContainsFunc(checked.Unrun, func(why string) bool {
		return strings.HasPrefix(why, "the coverage check couldn't run: ") && strings.Contains(why, "mode sideways")
	}) {
		test.Errorf("the checks that couldn't run are %q, want coverage among them, naming the line", checked.Unrun)
	}
	if !strings.HasPrefix(checked.Refusal(), "Plan judged the change only in part: ") {
		test.Errorf("the refusal is %q, want Plan's", checked.Refusal())
	}
}
