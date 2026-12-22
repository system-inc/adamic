package executors

import (
	"slices"
	"strings"
	"testing"
)

// gateRules are the executor rules of executors.txt as adamic main holds them, with its modes, a comment, an allow
// line, a reads line and its guard-only line between them.
const gateRules = "# executor  glob\n" +
	"mode enforce\n" +
	"mode guard-reads\n" +
	"# allow: cloud *: generated_test.go's comment is wider than the read\n" +
	"darwin      go/internal/apple/*\n" +
	"darwin      examples/apple/*\n" +
	"inert       *.md\n" +
	"inert       *.log\n" +
	"inert       *.log.gz\n" +
	"inert       *.stdout\n" +
	"inert       *.stderr\n" +
	"inert       *.exit\n" +
	"inert       */evidence/*\n" +
	"inert       documentation/velocity/*\n" +
	"inert       go/progress/meter/runs/*\n" +
	"inert       prototypes/*.py\n" +
	"inert       prototypes/*.c\n" +
	"inert       go/progress/reports/*\n" +
	"inert       documentation/*\n" +
	"inert       notes/*\n" +
	"inert       review/*\n" +
	"inert       logs/*\n" +
	"inert       examples/*\n" +
	"build       go.mod\n" +
	"build       go.sum\n" +
	"build       go.work\n" +
	"build       go.work.sum\n" +
	"build       */go.mod\n" +
	"build       */go.sum\n" +
	"package:go/progress/lane  adamic/language/*\n" +
	"cohere      cohere\n" +
	"cohere      libraries/cohere\n" +
	"cohere      CohereSettings.json\n" +
	"cohere      cohere-mirrors.json\n" +
	"package:go/tests/oracle  go/tests/oracle/node/*\n" +
	"package:go/compiler/load    tsconfig.json\n" +
	"package:go/compiler/load    .gitmodules\n" +
	"package:cloud            install.sh\n" +
	"workers        go/tests/workers/*\n" +
	"bench-workers  go/performance/workers/*.mjs\n" +
	"catalog        go/command/steward/catalog/bugs/*\n" +
	"inert          verify/coverage/*\n" +
	"a-check        *.a\n" +
	"cohere      Cohere.jsonc\n" +
	"inert       .claude/*\n" +
	"a-check-exempt examples/apple/exempt/*.a\n" +
	"a-check-exempt review/*\n" +
	"reads cloud go/command/steward/policy/generated.json generated\n" +
	"guard-only cloud go/command/steward/policy/generated.json generated\n"

// A glob matches as Python's fnmatch.fnmatchcase reads it, each verdict here the one Python gives: * and ? span
// directories, a class matches one character it holds, case counts, and a glob without a wildcard is the one path it
// spells. The cases are those the steps' own readers were tested with, and the gate's globs. Mutant: * stops at /, and
// every glob reaching below its first directory reads false.
func TestExecutorsMatchReadsAGlobAsPythonsFnmatchcase(test *testing.T) {
	test.Parallel()
	for _, example := range []struct {
		pattern string
		name    string
		want    bool
	}{
		{pattern: "notes/*.a", name: "notes/deep/x.a", want: true},
		{pattern: "notes/*.a", name: "notes/x.a", want: true},
		{pattern: "notes/*.a", name: "notes.a", want: false},
		{pattern: "review/*", name: "review/x.a", want: true},
		{pattern: "*.md", name: "go/internal/apple/README.md", want: true},
		{pattern: "go/internal/apple/*", name: "go/internal/apple/generate/generate.go", want: true},
		{pattern: "examples/apple/exempt/*.a", name: "examples/apple/exempt/fixture.a", want: true},
		{pattern: "*.a", name: "stage3/probe.a", want: true},
		{pattern: "go/internal/apple/*", name: "cloud/run.go", want: false},
		{pattern: "go/tests/workers/*", name: "go/tests/workers/compute/verify.mjs", want: true},
		{pattern: "go/performance/workers/*.mjs", name: "go/performance/workers/deep/time.mjs", want: true},
		{pattern: "go/performance/workers/*.mjs", name: "go/performance/workers/config.capnp", want: false},
		{pattern: "go/performance/*", name: "go/performance/workers/config.capnp", want: true},
		{pattern: "go/performance/*.a", name: "bench/x.mjs", want: false},
		{pattern: "*/go.mod", name: "go.mod", want: false},
		{pattern: "*/go.mod", name: "libraries/cohere/go.mod", want: true},
		{pattern: "adamic/language/*", name: "adamic/language/adapt/run.sh", want: true},
		{pattern: "libraries/cohere", name: "libraries/cohere", want: true},
		{pattern: "libraries/cohere", name: "libraries/cohere/go.mod", want: false},
		{pattern: "tsconfig.json", name: "tsconfig.json", want: true},
		{pattern: "*", name: "Settings.jsonc", want: true},
		{pattern: "*.jsonc", name: "Settings.jsonc", want: true},
		{pattern: "*.jsonc", name: "data/Settings.jsonc", want: true},
		{pattern: "*/evidence/*", name: "stage3/runs/evidence/x.log", want: true},
		{pattern: "*.log.gz", name: "logs/run.log.gz", want: true},
		{pattern: "documentation/velocity/*", name: "documentation/velocity/a/b.md", want: true},
		{pattern: "*.md", name: "README.md", want: true},
		{pattern: "*.MD", name: "README.md", want: false},
		{pattern: "data/[abc]*.txt", name: "data/b/x.txt", want: true},
		{pattern: "data/[abc]*.txt", name: "data/d.txt", want: false},
		{pattern: "[a-z0-9]x", name: "7x", want: true},
		{pattern: "[a-z0-9]x", name: "Ax", want: false},
		{pattern: "a[[]b", name: "a[b", want: true},
		{pattern: "[é-z]x", name: "éx", want: false},
		{pattern: "[à-ÿ]x", name: "éx", want: true},
		{pattern: "a?b", name: "a/b", want: true},
		{pattern: "a?b", name: "ab", want: false},
		{pattern: "a[/]b", name: "a/b", want: true},
	} {
		if got := Match(example.pattern, example.name); got != example.want {
			test.Errorf("Match(%q, %q) = %t, want %t", example.pattern, example.name, got, example.want)
		}
	}
	// Python matches a [ opening no class as itself, and path.Match reads no such glob, so it matches nothing here
	// and Parse refuses a policy holding one.
	if Match("go/tests/workers/[x", "go/tests/workers/[x") {
		test.Error("a glob path.Match can't read matched")
	}
}

// The gate's own rules read in file order, the comments, modes, allow, reads and guard-only lines no rules and the
// exemptions apart from them; a path falls to the first rule whose glob matches it, darwin's
// go/internal/apple/README.md before inert's *.md; and an exemption is no executor. Mutant: the last matching rule is
// read, and the darwin paths go to inert. Mutant: a guard-only line read as a rule, and the file doesn't parse.
func TestExecutorsParseReadsTheGatesRulesInFileOrder(test *testing.T) {
	test.Parallel()
	policy, parseError := Parse([]byte(gateRules))
	if parseError != nil {
		test.Fatal(parseError)
	}
	if len(policy.Rules) != 41 || policy.Rules[0] != (Rule{Executor: "darwin", Glob: "go/internal/apple/*"}) ||
		policy.Rules[40] != (Rule{Executor: "inert", Glob: ".claude/*"}) {
		test.Errorf("the rules are %v, want the gate's 41 in file order", policy.Rules)
	}
	if !slices.Equal(policy.Exemptions, []string{"examples/apple/exempt/*.a", "review/*"}) {
		test.Errorf("the exemptions are %q", policy.Exemptions)
	}
	if !policy.Modes["enforce"] || !policy.Modes["guard-reads"] || !policy.Enforced() {
		test.Errorf("the modes are %v, want enforce and guard-reads, enforcing", policy.Modes)
	}
	for changedPath, want := range map[string]string{
		"go/internal/apple/README.md":            "darwin",
		"examples/apple/x.a":                     "darwin",
		"examples/apple/exempt/fixture.a":        "darwin",
		"examples/other/x.a":                     "inert",
		"adamic/language/adapt/notes.md":         "inert",
		"adamic/language/adapt/run.sh":           "package:go/progress/lane",
		"libraries/cohere/go.mod":                "build",
		"libraries/cohere":                       "cohere",
		"go/performance/workers/deep/time.mjs":   "bench-workers",
		"go/tests/workers/compute/README.md":     "inert",
		"go/command/steward/catalog/bugs/x.json": "catalog",
		"prototypes/x.a":                         "a-check",
		"Cohere.jsonc":                           "cohere",
		"go/command/steward/main.go":             "",
		".claude/settings.json":                  "inert",
		"go.mod":                                 "build",
		"go/tests/oracle/node/node.mjs":          "package:go/tests/oracle",
		"documentation/velocity/a/b.json":        "inert",
	} {
		if got := policy.FirstExecutor(changedPath); got != want {
			test.Errorf("FirstExecutor(%q) = %q, want %q", changedPath, got, want)
		}
	}
	for programPath, want := range map[string]string{
		"examples/apple/exempt/deep/x.a": "examples/apple/exempt/*.a",
		"review/x.a":                     "review/*",
		"examples/apple/x.a":             "",
	} {
		if got := policy.ExemptedBy(programPath); got != want {
			test.Errorf("ExemptedBy(%q) = %q, want %q", programPath, got, want)
		}
	}
	if !policy.Names("darwin") || !policy.Names("workers") || policy.Names(ExemptionWord) || policy.Names("vet") {
		test.Error("Names reads the executors wrong: darwin and workers are named, an exemption and vet aren't")
	}
	reporting, reportingError := Parse([]byte("mode report\ninert *.md\n"))
	if reportingError != nil || reporting.Enforced() {
		test.Errorf("a file saying `mode report` read as %v, %v, want not enforcing", reporting, reportingError)
	}
}

// A file that says nothing sure doesn't parse, each saying the line it stops at: a rule or exemption without its glob
// or with a word past it, a history line without its glob or its why or with a glob of two words, a glob path.Match
// can't read, a mode line without its mode or with one no check knows, and enforce beside report. Mutants: a line that
// doesn't parse is skipped; a history line is read whatever it holds.
func TestExecutorsParseRefusesAFileThatSaysNothingSure(test *testing.T) {
	test.Parallel()
	for content, want := range map[string]string{
		"inert\n":                           "executors.txt:1 holds \"inert\", not a rule",
		"inert *.md\ninert *.log too\n":     "executors.txt:2 holds \"inert *.log too\", not a rule",
		"a-check-exempt\n":                  "executors.txt:1 holds \"a-check-exempt\", not an exemption",
		"a-check-exempt a b\n":              "executors.txt:1 holds \"a-check-exempt a b\", not an exemption",
		"workers go/tests/workers/[x\n":     "executors.txt:1's glob \"go/tests/workers/[x\" can't be matched",
		"a-check-exempt [x\n":               "executors.txt:1's glob \"[x\" can't be matched",
		"# renames-history:\n":              "not a history line",
		"# renames-history: a.json\n":       "not a history line",
		"# renames-history: a.json: \n":     "not a history line",
		"# renames-history: a b: why\n":     "not a history line",
		"# renames-history: [x: why\n":      "whose glob \"[x\" can't be matched",
		"mode\n":                            "executors.txt:1 holds \"mode\", not a mode line",
		"inert *.md\nmode sometimes\n":      "executors.txt:2 holds \"mode sometimes\", not a mode line",
		"mode enforce\nmode report\n":       "both `mode enforce` and `mode report`",
		"  # indented comment\nreads a b\n": "",
	} {
		_, parseError := Parse([]byte(content))
		said := ""
		if parseError != nil {
			said = parseError.Error()
		}
		if (want == "") != (said == "") || !strings.Contains(said, want) {
			test.Errorf("Parse(%q) said %q, want %q", content, said, want)
		}
	}
}

// A history line is a comment to every reader but this one, which reads its glob apart from the rules and the
// exemptions, in file order; a file falls to the first one that matches it. Mutant: Parse reads a history line as the
// comment it is to run.py, and no glob is kept.
func TestExecutorsParseReadsHistoryApartFromTheRules(test *testing.T) {
	test.Parallel()
	policy, parseError := Parse([]byte("inert       *.md\n" +
		"# renames-history: go/command/adamic_gate/timings.json: measured data, whose keys name what was measured\n" +
		"  # renames-history: documentation/verification/*: proofs as they ran\n"))
	if parseError != nil {
		test.Fatal(parseError)
	}
	if !slices.Equal(policy.History, []string{"go/command/adamic_gate/timings.json", "documentation/verification/*"}) {
		test.Errorf("the history globs are %q", policy.History)
	}
	if len(policy.Rules) != 1 || len(policy.Exemptions) != 0 {
		test.Errorf("the rules are %v and the exemptions %q, want inert's one rule and none", policy.Rules,
			policy.Exemptions)
	}
	for file, want := range map[string]string{
		"go/command/adamic_gate/timings.json":   "go/command/adamic_gate/timings.json",
		"documentation/verification/a/proof.md": "documentation/verification/*",
		"documentation/records.md":              "",
	} {
		if got := policy.HistoryBy(file); got != want {
			test.Errorf("HistoryBy(%q) = %q, want %q", file, got, want)
		}
	}
	if got := policy.FirstExecutor("go/command/adamic_gate/timings.json"); got != "" {
		test.Errorf("FirstExecutor of the timings is %q, want none: a history line is no rule", got)
	}
}
