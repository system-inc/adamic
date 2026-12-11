package plan

import (
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// readsRulesJudged is what the checks read of the change from base to candidate in made's repository, with its
// checkout at the candidate.
func readsRulesJudged(test *testing.T, made gate_fixture.Repository, base string, candidate string) judged {
	test.Helper()
	git := gate.Change{Base: base, Candidate: candidate, Repository: made.Root}.Git()
	changes, changesError := gate.ReadChangedPaths(git, base, candidate)
	if changesError != nil {
		test.Fatal(changesError)
	}
	return judged{root: made.Root, git: git, base: base, candidate: candidate, changes: changes}
}

// readsRulesExecutors is the executors.txt of the base here: allow lines with their why, one naming a glob a rule
// reds, which it can't exempt, and the reads line its comment makes.
const readsRulesExecutors = "# allow: reader gone/*: the test asks for it on purpose\n" +
	"# allow: reader *.jsonc: a base's allow exempts no reads rule\n" +
	"reads reader data/*.txt\n"

// A glob is apart when Python's fnmatch and Go's path.Match read it differently, as run.py's readsGlobApart says,
// and alike otherwise: each verdict here is the one run.py gives. Mutant: a class opening [! reads alike, and
// data/[!x]* goes unnamed.
func TestReadsGlobApartAgreesWithRunPy(test *testing.T) {
	test.Parallel()
	for glob, apart := range map[string]bool{
		"data/*.txt":      false,
		"data/[abc]*.txt": false,
		"data/[a-z0-9]x":  false,
		"a[[]b":           false,
		"[é-z]x":          false,
		"data/[!x]*":      true,
		"data/[^x]*":      true,
		`data\*.txt`:      true,
		"data/[]x]":       true,
		"data/[a-]x":      true,
		"data/[-a]x":      true,
		"data/[a":         true,
		"x[a-c-e]":        true,
		"x[a]y[b":         true,
		"x[]":             true,
	} {
		if said := readsGlobApart(glob); (said != "") != apart {
			test.Errorf("readsGlobApart(%q) = %q, want apart %t", glob, said, apart)
		}
	}
}

// The reads rules name each red on its own line and nothing else: a comment's glob read apart, in a package or in
// none; a contents comment matching the root's Performance.jsonc, a bare * among them; a generated list naming it,
// and one the planner can't read; a Performance.jsonc the change adds or moves outside the root; and an allow line
// the candidate writes without its why. A paths comment of *, a narrow contents glob, a bounded list, the root's own
// Performance.jsonc, one outside the root the change didn't touch, a comment in no package matching the root's file,
// and a comment under testdata pass. No allow line exempts a red, the base's or the candidate's. Mutants: a paths
// comment judged as a contents one, a generated list's paths unread, and the root's Performance.jsonc named.
func TestReadsRulesNameEachRedOnItsLine(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(map[string]string{
		"go.mod":                   goModule,
		"reader/reader_test.go":    "package reader\n\n// Reads: data/*.txt\n",
		"data/a.txt":               "a\n",
		"kept/Performance.jsonc":   "{}\n",
		"legacy/Performance.jsonc": "{\"legacy\": true}\n",
		"go/command/steward/policy/executors.txt": readsRulesExecutors,
	})
	candidate := made.Commit(map[string]string{
		"reader/rules_test.go": "package reader\n\n" +
			"// Reads: data/[!x]*\n" +
			"// Reads: *.jsonc\n" +
			"// Reads: *\n" +
			"// Reads paths: *\n" +
			"// Reads: data/[a-z]*.txt\n" +
			"// Reads generated: lists/reach.json\n" +
			"// Reads generated: lists/untracked.json\n" +
			"// Reads generated: lists/broken.json\n" +
			"// Reads generated: lists/bounded.json\n",
		"lists/reach.json":   "{\"maxFiles\": 1, \"files\": [{\"path\": \"Performance.jsonc\"}]}\n",
		"lists/broken.json":  "{\"maxFiles\": 1, \"files\": [{\"path\": \"data/a.txt\", \"extra\": 1}]}\n",
		"lists/bounded.json": "{\"maxFiles\": 1, \"files\": [{\"under\": \"data/\", \"suffix\": \".txt\"}]}\n",
		"nested/go.mod":      "module example.com/nested\n\ngo 1.24\n",
		"nested/nested.go": "package nested\n\n" +
			"// Reads: [!y]*\n" +
			"// Reads: Performance.jsonc\n",
		"reader/testdata/fixture.go": "package fixture\n\n// Reads: [!z]*\n",
		"Performance.jsonc":          "{}\n",
		"sub/Performance.jsonc":      "{}\n",
		"moved/Performance.jsonc":    "{\"legacy\": true}\n",
		"go/command/steward/policy/executors.txt": readsRulesExecutors +
			"# allow: reader *.jsonc\n" +
			"# allow: reader data/[!x]*: the candidate's own\n" +
			"# allow: reader *: the candidate's own\n",
	}, "legacy/Performance.jsonc")
	found, checkError := checkReadsRules(readsRulesJudged(test, made, base, candidate))
	if checkError != nil {
		test.Fatal(checkError)
	}
	want := []string{
		"go/command/steward/policy/executors.txt:4 ReadsAllowWithoutWhy",
		"moved/Performance.jsonc PerformanceOutsideRoot",
		"nested/nested.go:3 ReadsGlobApart",
		"reader/rules_test.go:3 ReadsGlobApart",
		"reader/rules_test.go:4 ReadsPerformance",
		"reader/rules_test.go:5 ReadsPerformance",
		"reader/rules_test.go:8 ReadsPerformance",
		"reader/rules_test.go:9 ReadsGeneratedUnbounded",
		"reader/rules_test.go:10 ReadsGeneratedUnbounded",
		"sub/Performance.jsonc PerformanceOutsideRoot",
	}
	slices.Sort(want)
	if got := places(found.reds); !slices.Equal(got, want) {
		test.Errorf("the reads rules found %v, want %v", got, want)
	}
	if len(found.notes) != 0 {
		test.Errorf("the reads rules noted %v, want nothing", places(found.notes))
	}
}

// The base's allow lines are the policy the change is judged by, so one there without its why is a base file that
// doesn't parse, and the check can't run, which refuses Plan, even when the candidate writes the why for itself; and
// once the base's line is whole, the candidate taking the why away is the candidate's red. Mutant: the allow lines
// are read at the candidate alone, and the broken base passes.
func TestReadsRulesJudgeAllowLinesByTheBasesFile(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	brokenBase := made.Commit(map[string]string{
		"go.mod":                goModule,
		"reader/reader_test.go": "package reader\n\n// Reads: data/*.txt\n",
		"data/a.txt":            "a\n",
		"go/command/steward/policy/executors.txt": "reads reader data/*.txt\n# allow: cloud *:\n",
	})
	fixed := made.Commit(map[string]string{
		"go/command/steward/policy/executors.txt": "reads reader data/*.txt\n# allow: cloud *: the list bounds the read\n",
	})
	_, checkError := checkReadsRules(readsRulesJudged(test, made, brokenBase, fixed))
	if checkError == nil {
		test.Fatal("a base allow line without its why let the check run, want it refused")
	}
	for _, said := range []string{brokenBase, "go/command/steward/policy/executors.txt:2", "fix it at the base"} {
		if !strings.Contains(checkError.Error(), said) {
			test.Errorf("the refusal says %q, want it to name %q", checkError, said)
		}
	}
	broken := made.Commit(map[string]string{
		"go/command/steward/policy/executors.txt": "reads reader data/*.txt\n# allow: cloud *:\n",
	})
	found, brokenError := checkReadsRules(readsRulesJudged(test, made, fixed, broken))
	if brokenError != nil {
		test.Fatal(brokenError)
	}
	if got, want := places(found.reds), []string{
		"go/command/steward/policy/executors.txt:2 ReadsAllowWithoutWhy",
	}; !slices.Equal(got, want) {
		test.Errorf("the reads rules found %v, want %v", got, want)
	}
}
