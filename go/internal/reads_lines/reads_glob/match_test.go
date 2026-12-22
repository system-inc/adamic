package reads_glob

import "testing"

// A glob matches as Python's fnmatch.fnmatchcase reads it, each verdict here the one Python gives: * and ? span
// directories, a class matches one character it holds, case counts, and a glob without a wildcard is the one path it
// spells. The cases are those the steps' own readers were tested with, and the gate's globs. Mutant: * stops at /, and
// every glob reaching below its first directory reads false.
func TestMatchReadsAGlobAsPythonsFnmatchcase(test *testing.T) {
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
	// and executors.Parse refuses a policy holding one.
	if Match("go/tests/workers/[x", "go/tests/workers/[x") {
		test.Error("a glob path.Match can't read matched")
	}
}
