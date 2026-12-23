package reads_lines

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/tests/helpers/tracked"
)

// A run pattern starts the tests it names, whole or by their start. One put together from pieces starts what the file's
// other strings name, but for a kind's word alone; one that matches nothing starts nothing; a word that only ends in
// -run is no flag. Mutant: a pattern from pieces not told, and TestTable's names start nothing.
func TestARunPatternStartsTheTestsItsFileNames(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name      string
		source    string
		starts    []string
		assembles bool
	}{
		{"a name after the flag", `var a = "-test.run=^TestOne$"`, []string{"TestOne"}, false},
		{
			"a command's words",
			"var a = `go test -run 'TestTwo|TestThree' ./x`",
			[]string{"TestTwo", "TestThree"},
			false,
		},
		{
			"a name elsewhere in the command",
			"var a = `echo \"Test\"; go test -run '^TestOne$' ./x`",
			[]string{"TestOne"},
			false,
		},
		{
			"a pattern from pieces",
			"var pins = []string{\"TestTable\", \"Test\"}\nvar a = \"-test.run=^\" + pins[0] + \"$\"",
			[]string{"TestTable"},
			true,
		},
		{"the flag alone", "var a = []string{\"-run\", pattern}", nil, true},
		{"a pattern that matches nothing", `var a = "-test.run=^$"`, nil, false},
		{"another flag's end", `var a, b = "--dry-run", "TestOne"`, nil, false},
		{"a comment", "// go test -run TestOne\nvar a = 1", nil, false},
	} {
		spelled := spelledInFile("standin.go", []byte("package standin\n\n"+row.source+"\n"))
		if !slices.Equal(spelled.starts, row.starts) || spelled.assembles != row.assembles {
			test.Errorf("%s: starts %q, from pieces %t, want %q and %t", row.name, spelled.starts, spelled.assembles,
				row.starts, row.assembles)
		}
	}
}

// Every file of the tree that puts a run pattern together from pieces and names no test in a string is here, with why
// no product run starts a test through it that the lines need. A new one is red until someone reads what it starts.
// Mutant: the files that name no test not told, and every row here is stale.
func TestEveryRunPatternSaysWhatItStarts(test *testing.T) {
	test.Parallel()
	reasons := map[string]string{}
	for _, row := range []string{
		"go/command/adamic_gate/resume.go: the old gate's own command, over whole packages",
		"go/command/steward/gate/gate_fixture/tool_runs.go: a message that says how to record a tool's runs",
		"go/command/steward/product_recipes/cmd/cover/run.go: a command run by hand in a job, over product tests " +
			"alone, each a root by its own name",
		"go/command/steward/unit_key/build_sites/site.go: the table of the go command's flags that take a value",
		"go/compiler/build_cache/cmd/product_identity/main.go: a command that runs product tests, each a root by " +
			"its own name",
		"go/compiler/native/regexp_witness_closure_test.go: its mutants, ordinary tests that start an ordinary test " +
			"of their own package by a name in testdata/regexp-witness-closure-mutants.json",
		"go/progress/census/latent/overlay_gate_test.go: the tests its overlay's templates declare, each named by its " +
			"template and held in a binary the overlay's product builds, none of them a product test",
	} {
		name, reason, _ := strings.Cut(row, ": ")
		reasons[name] = reason
	}
	root, absolutePathError := filepath.Abs(filepath.Join("..", "..", ".."))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	// Reads: *.go
	paths, pathsError := tracked.PathsUnder(root, ".", "testdata")
	if pathsError != nil {
		test.Fatal(pathsError)
	}
	spelled, spelledError := spelledTestsIn(root, slices.DeleteFunc(paths, func(name string) bool {
		return !strings.HasSuffix(name, ".go") || slices.Contains(strings.Split(name, "/"), "testdata")
	}))
	if spelledError != nil {
		test.Fatal(spelledError)
	}
	for _, name := range spelled.unnamed {
		if reasons[name] == "" {
			test.Errorf("%s puts a -run pattern together from pieces and names no test in a string, so nothing says "+
				"what it starts: write the names whole in the file, or say here why no product run needs them", name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(reasons)) {
		if !slices.Contains(spelled.unnamed, name) {
			test.Errorf("%s has a reason here and doesn't need one", name)
		}
	}
}
