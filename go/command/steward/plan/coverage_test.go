package plan

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/gate/executors"
	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// The root package owns the files it embeds, as run.py's packageOwner owns them, since the nearest package above a
// path below the root is never the root: a directory pattern's files at any depth, but those under a name starting
// with . or _, which only all: embeds; a glob's matches, its * stopping at /; a test file's patterns; and a file only
// darwin builds. Nothing in a nested module is embedded, nor a pattern in a file no platform builds or in a string,
// a deleted file is owned by what embedded it at the base, and a file two packages embed is the nearer one's.
// Mutant: ownership ignores embedding, and every embedded file goes red.
func TestCoverageOwnsTheFilesTheRootPackageEmbeds(test *testing.T) {
	test.Parallel()
	made := newFixture(test)
	embedding := "package standin\n\nimport \"embed\"\n\n" +
		"//go:embed assets\nvar assets embed.FS\n\n" +
		"//go:embed all:kept\nvar kept embed.FS\n\n" +
		"//go:embed config/*.json\nvar configs embed.FS\n\n" +
		"//go:embed library\nvar library embed.FS\n"
	// Each file below embeds one file into a string, for which it imports embed.
	embeddingInATest := "package standin\n\nimport _ \"embed\"\n\n//go:embed fixtures/input.txt\nvar input string\n"
	embeddingOnDarwin := "//go:build darwin\n\npackage standin\n\nimport _ \"embed\"\n\n" +
		"//go:embed apple/notes.txt\nvar notes string\n"
	embeddingNowhere := "//go:build ignore\n\npackage main\n\nimport _ \"embed\"\n\n" +
		"//go:embed ignored/x.txt\nvar x string\n"
	base := made.commit(map[string]string{
		"go.mod":         goModule,
		"embed.go":       embedding,
		"assets/old.txt": "old\n",
	})
	candidate := made.commit(map[string]string{
		"embed.go":           embedding + "\n// Changed.\n",
		"embed_test.go":      embeddingInATest,
		"darwin_only.go":     embeddingOnDarwin,
		"ignored.go":         embeddingNowhere,
		"words.go":           "package standin\n\nconst words = \"//go:embed strings/x.txt\"\n",
		"library/library.go": "package library\n\nimport \"embed\"\n\n//go:embed data\nvar data embed.FS\n",

		"assets/logo.txt":           "logo\n",
		"assets/deep/more.txt":      "more\n",
		"assets/_draft.txt":         "draft\n",
		"assets/.cache/x.txt":       "cached\n",
		"assets/module/go.mod":      "module example.com/inner\n\ngo 1.24\n",
		"assets/module/inner.txt":   "inner\n",
		"kept/_underscored.txt":     "kept\n",
		"kept/.dotted/deep.txt":     "kept\n",
		"config/a.json":             "{}\n",
		"config/sub/b.json":         "{}\n",
		"fixtures/input.txt":        "input\n",
		"apple/notes.txt":           "notes\n",
		"ignored/x.txt":             "ignored\n",
		"strings/x.txt":             "words\n",
		"unembedded/standalone.txt": "nobody's\n",
		"library/data/held.txt":     "held\n",
	}, "assets/old.txt")
	found, checkError := checkCoverage(made.judged(base, candidate))
	if checkError != nil {
		test.Fatal(checkError)
	}
	wantReds := []string{
		"assets/.cache/x.txt Uncovered",
		"assets/_draft.txt Uncovered",
		"assets/module/go.mod Uncovered",
		"assets/module/inner.txt Uncovered",
		"config/sub/b.json Uncovered",
		"ignored/x.txt Uncovered",
		"strings/x.txt Uncovered",
		"unembedded/standalone.txt Uncovered",
	}
	if got := places(found.reds); !slices.Equal(got, wantReds) {
		test.Errorf("coverage's reds are %v, want %v", got, wantReds)
	}
	if len(found.notes) != 0 {
		test.Errorf("coverage's notes are %v, want none", places(found.notes))
	}
	git := made.change(base, candidate).Git()
	entries, treeError := treeAt(git, candidate)
	if treeError != nil {
		test.Fatal(treeError)
	}
	packages, packagesError := packagesIn(git, entries)
	if packagesError != nil {
		test.Fatal(packagesError)
	}
	embedded, embeddedError := embeddedIn(git, candidate, entries, packages)
	if embeddedError != nil {
		test.Fatal(embeddedError)
	}
	for file, embedder := range map[string]string{
		"assets/logo.txt":       ".",
		"library/data/held.txt": "library",
		"library/library.go":    ".",
	} {
		if embedded[file] != embedder {
			test.Errorf("%s is embedded by %q, want %q", file, embedded[file], embedder)
		}
	}
}

// A path's package is its own directory's, else the one that embeds it, else the nearest above it, run.py's
// packageOwner's order. Mutant: the nearest package above comes before the embedder, and a/b/c/x.txt is a/b's.
func TestAnEmbedderOwnsAFileBeforeTheNearestPackageAbove(test *testing.T) {
	test.Parallel()
	packages := map[string]bool{"a": true, "a/b": true, "a/b/c/d": true}
	embedded := map[string]string{"a/b/c/x.txt": "a", "a/b/c/d/y.txt": "a"}
	for _, each := range []struct {
		path  string
		owner string
		owned bool
	}{
		{path: "a/b/c/x.txt", owner: "a", owned: true},
		{path: "a/b/c/d/y.txt", owner: "a/b/c/d", owned: true},
		{path: "a/b/c/z.txt", owner: "a/b", owned: true},
		{path: "documentation/x.txt"},
	} {
		owner, owned := packageOwner(packages, embedded, each.path)
		if owner != each.owner || owned != each.owned {
			test.Errorf("%s is owned by %q (%t), want %q (%t)", each.path, owner, owned, each.owner, each.owned)
		}
	}
}

// Under the base's `mode report` an uncovered path is a note, and under `mode enforce`, or no mode line, a red. The
// mode is read at the base: a change that turns reporting on for itself is still failed by the base's enforcing, and
// one that turns enforcing back on is judged by the base's reporting. Mutant: the mode is read at the candidate, and
// both changes are judged the other way.
func TestCoverageIsJudgedByTheBasesMode(test *testing.T) {
	test.Parallel()
	made := newFixture(test)
	unmoded := made.commit(map[string]string{"go.mod": goModule, reads_lines.ExecutorsPath: "inert *.md\n"})
	silent := made.commit(map[string]string{"documentation/silent.txt": "no mode line\n"})
	enforcing := made.commit(map[string]string{reads_lines.ExecutorsPath: "mode enforce\ninert *.md\n"})
	reporting := made.commit(map[string]string{
		reads_lines.ExecutorsPath:   "mode report\ninert *.md\n",
		"documentation/first.txt":   "first\n",
		"documentation/covered.md":  "covered\n",
		"documentation/unruled.txt": "unruled\n",
	})
	enforcingAgain := made.commit(map[string]string{
		reads_lines.ExecutorsPath:  "mode enforce\ninert *.md\n",
		"documentation/second.txt": "second\n",
	})
	for _, each := range []struct {
		name      string
		base      string
		candidate string
		reds      []string
		notes     []string
	}{
		{
			name:      "no mode line",
			base:      unmoded,
			candidate: silent,
			reds:      []string{"documentation/silent.txt Uncovered"},
		},
		{
			name:      "the change asks for report over the base's enforce",
			base:      enforcing,
			candidate: reporting,
			reds: []string{
				"documentation/first.txt Uncovered",
				"documentation/unruled.txt Uncovered",
				reads_lines.ExecutorsPath + " Uncovered",
			},
		},
		{
			name:      "the change asks for enforce over the base's report",
			base:      reporting,
			candidate: enforcingAgain,
			notes:     []string{"documentation/second.txt Uncovered", reads_lines.ExecutorsPath + " Uncovered"},
		},
	} {
		found, checkError := checkCoverage(made.judged(each.base, each.candidate))
		if checkError != nil {
			test.Fatalf("%s: %v", each.name, checkError)
		}
		if got := places(found.reds); !slices.Equal(got, each.reds) {
			test.Errorf("%s: coverage's reds are %v, want %v", each.name, got, each.reds)
		}
		if got := places(found.notes); !slices.Equal(got, each.notes) {
			test.Errorf("%s: coverage's notes are %v, want %v", each.name, got, each.notes)
		}
		for _, note := range found.notes {
			if !strings.Contains(note.Message, "`mode report` records it without failing") {
				test.Errorf("%s: the note on %s says %q", each.name, *note.File, note.Message)
			}
		}
	}
}

// The gate's own executors.txt, its policy lines as adamic main holds them, reads as its rules in file order and
// enforcing: the comments, the allow and allow-launch lines, the reads lines, a second mode and the a-check exemption
// are no rules, and a rule's glob may be spaced from its executor by any run of spaces.
func TestCoverageReadsTheGatesExecutorRulesAsWritten(test *testing.T) {
	test.Parallel()
	made := newFixture(test)
	gatePolicy := "# The gate's policy, read at the change's base by go/command/steward.\n" +
		"#\n" +
		"# \"mode report\" records uncovered paths in fast.json without failing; \"mode enforce\" makes them red.\n" +
		"mode enforce\n" +
		"mode guard-reads\n" +
		"# allow: cloud *: generated_test.go:155's comment is wider than the read\n" +
		"#\n" +
		"# executor  glob\n" +
		"darwin      go/internal/apple/*\n" +
		"inert       *.md\n" +
		"build       */go.mod\n" +
		"package:go/progress/lane  adamic/language/*\n" +
		"cohere      libraries/cohere\n" +
		"package:go/compiler/load    tsconfig.json\n" +
		"bench-workers  go/performance/workers/*.mjs\n" +
		"a-check        *.a\n" +
		"a-check-exempt stage3/probes/*.a\n" +
		"\n" +
		"# allow-launch: go/progress/lane go/tests/helpers/child_guard.Capture: starts the command its caller built\n" +
		"reads cloud go/command/steward/policy/generated.json generated\n" +
		"reads go/tests/oracle go/tests/oracle/node/*.mjs\n"
	commit := made.commit(map[string]string{"go.mod": goModule, reads_lines.ExecutorsPath: gatePolicy})
	git := made.change(commit, commit).Git()
	entries, treeError := treeAt(git, commit)
	if treeError != nil {
		test.Fatal(treeError)
	}
	policy, policyError := executorPolicyIn(git, entries)
	if policyError != nil {
		test.Fatal(policyError)
	}
	want := []executors.Rule{
		{Executor: "darwin", Glob: "go/internal/apple/*"},
		{Executor: "inert", Glob: "*.md"},
		{Executor: "build", Glob: "*/go.mod"},
		{Executor: "package:go/progress/lane", Glob: "adamic/language/*"},
		{Executor: "cohere", Glob: "libraries/cohere"},
		{Executor: "package:go/compiler/load", Glob: "tsconfig.json"},
		{Executor: "bench-workers", Glob: "go/performance/workers/*.mjs"},
		{Executor: "a-check", Glob: "*.a"},
	}
	if !slices.Equal(policy.Rules, want) || !policy.Enforced() {
		test.Errorf("the rules are %v, enforcing %t; want %v, enforcing", policy.Rules, policy.Enforced(), want)
	}
}

// A base executors.txt the gate can't read for sure leaves coverage unable to run, which Plan ends refused, never red,
// whatever the candidate's file says: a rule without its glob or with a word past it, a mode line without its mode or
// with one no check knows, enforce beside report, and a symbolic link in the file's place. A candidate that breaks its
// own file is judged by the base's. Mutant: a line that doesn't parse is skipped, and each base reads as no rules.
func TestCoverageCantRunOnABaseExecutorsFileThatDoesntParse(test *testing.T) {
	test.Parallel()
	made := newFixture(test)
	made.commit(map[string]string{"go.mod": goModule})
	for _, each := range []struct {
		executors string
		says      string
	}{
		{executors: "inert\n", says: reads_lines.ExecutorsPath + ":1 holds \"inert\", not a rule"},
		{executors: "inert *.md\ninert *.log too\n", says: reads_lines.ExecutorsPath + ":2 holds \"inert *.log too\""},
		{executors: "mode\n", says: "not a mode line"},
		{executors: "inert *.md\nmode sometimes\n", says: ":2 holds \"mode sometimes\", not a mode line"},
		{executors: "mode enforce\nmode report\n", says: "both `mode enforce` and `mode report`"},
	} {
		base := made.commit(map[string]string{reads_lines.ExecutorsPath: each.executors})
		candidate := made.commit(map[string]string{
			reads_lines.ExecutorsPath:   "inert *.md\ninert *.txt\n",
			"documentation/changed.txt": each.executors,
		})
		_, checkError := checkCoverage(made.judged(base, candidate))
		if checkError == nil || !strings.Contains(checkError.Error(), each.says) {
			test.Errorf(
				"a base executors.txt of %q gave %v, want an error saying %q",
				each.executors,
				checkError,
				each.says,
			)
		}
	}

	full := filepath.Join(made.root, filepath.FromSlash(reads_lines.ExecutorsPath))
	if removeError := os.Remove(full); removeError != nil {
		test.Fatal(removeError)
	}
	if linkError := os.Symlink("../../go.mod", full); linkError != nil {
		test.Fatal(linkError)
	}
	linked := made.commit(nil)
	// The link goes first, since a file written in its place would be written through it.
	made.commit(nil, reads_lines.ExecutorsPath)
	valid := made.commit(map[string]string{reads_lines.ExecutorsPath: "inert *.md\n"})
	_, linkedError := checkCoverage(made.judged(linked, valid))
	if linkedError == nil || !strings.Contains(linkedError.Error(), "with mode 120000, not as a file") {
		test.Errorf("a base executors.txt that is a symbolic link gave %v, want an error naming its mode", linkedError)
	}

	broken := made.commit(map[string]string{
		reads_lines.ExecutorsPath: "inert\n",
		"documentation/a.md":      "a\n",
	})
	found, brokenError := checkCoverage(made.judged(valid, broken))
	if brokenError != nil {
		test.Fatalf("a candidate that breaks its own executors.txt gave %v, want its base's to judge it", brokenError)
	}
	want := []string{reads_lines.ExecutorsPath + " Uncovered"}
	if got := places(found.reds); !slices.Equal(got, want) {
		test.Errorf("a candidate that breaks its own executors.txt found %v, want %v", got, want)
	}
}

// A base executors.txt that doesn't parse, in any of the shapes executors.Parse refuses, ends Plan refused, exit 2,
// with coverage named as the check that couldn't run in Parse's own words, and never failed, though the change holds
// a path no rule covers. Mutant: a rule line that doesn't parse is skipped, and Plan fails on stray.txt, exit 1.
func TestABaseExecutorsFileThatDoesntParseRefusesPlan(test *testing.T) {
	test.Parallel()
	made, _ := compilerFixture(test)
	for _, shape := range slices.Sorted(maps.Keys(gate_fixture.UnparsedExecutors)) {
		unparsed := "inert *.md\n" + gate_fixture.UnparsedExecutors[shape]
		_, parseError := executors.Parse([]byte(unparsed))
		if parseError == nil {
			test.Fatalf("%s: executors.Parse read %q", shape, unparsed)
		}
		base := made.commit(map[string]string{reads_lines.ExecutorsPath: unparsed})
		candidate := made.commit(map[string]string{"stray.txt": shape + "\n"})
		run := runPlan(test, made, base, candidate)
		said := "Plan coverage: couldn't run: " + parseError.Error()
		if run.exitCode != 2 || !strings.Contains(run.standardOutput, said) {
			test.Errorf("%s: verify exited %d, want 2 saying %q\n%s", shape, run.exitCode, said, run.standardOutput)
		}
	}
}
