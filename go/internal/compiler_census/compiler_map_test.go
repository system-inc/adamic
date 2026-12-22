package compiler_census

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The committed compiler map is what Map generates from the tree, byte for byte, so a package that starts running the
// compiler is in the map the commit it does, and a hand edit of the map reds here: go/progress/drivers/scanner turned
// into a program and the hand-kept map never named it, so the queue refused its branch. Mutants: no launcher taken out
// (go/progress/lane and go/progress/adapted_tree name the whole compiler); no edges added (go/internal/split loses
// go/tests/oracle); the host's platform alone (on linux, go/performance/apple, a package only on darwin, is missed).
func TestTheCompilerMapIsGenerated(test *testing.T) {
	test.Parallel()
	// Reads: go/command/steward/policy/compiler-dependencies.json
	// Reads: *.go
	// go list opens the assembly and C files beside a package too, for their build constraints.
	// Reads: *.s
	// Reads: *.c
	root, absolutePathError := filepath.Abs(filepath.Join("..", "..", ".."))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	compilerMap, mapError := Map(root)
	if mapError != nil {
		test.Fatal(mapError)
	}
	generated, encodeError := compilerMap.Encoded()
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	committed, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(MapPath)))
	if readError != nil {
		test.Fatal(readError)
	}
	if !bytes.Equal(committed, generated) {
		differences, differencesError := mapDifferences(committed, generated)
		if differencesError != nil {
			test.Fatal(differencesError)
		}
		test.Fatalf(
			"%s isn't what the census generates; run go run ./go/internal/compiler_census/cmd/dependencies -write "+
				"at the repository's root and commit the file:\n%s",
			MapPath,
			strings.Join(differences, "\n"),
		)
	}
	test.Logf("%d packages and %d launchers, as generated", len(compilerMap.Packages), len(compilerMap.Launchers))
}

// Map on a stand-in repository: the census over every platform, less the declared launchers, with the declared edges
// added. A package that imports the compiler depends on it; one with an edge depends on the compiler and the edge's
// directory; a declared launcher is out; a declared launcher with an edge (as go/progress/lane is) depends on
// the edge's directory alone; and a package that is one only on darwin, or only on linux, is in whichever platform
// hosts the test. Mutants: no launcher taken out (launcher and lane name the compiler); no edges added (edged loses
// product, lane is missed); the host's platform alone (the other operating system's package is missed).
func TestTheMapIsTheCensusOfEveryPlatformLessLaunchersWithEdges(test *testing.T) {
	test.Parallel()
	files := map[string]string{
		"go.mod":                "module example.com/standin\n\ngo 1.24\n",
		"imports/imports.go":    "package imports\n\nconst compiler = \"github.com/system-inc/adamic/go/compiler/lower\"\n",
		"edged/edged.go":        "package edged\n\nimport _ \"os/exec\"\n",
		"product/product.go":    "package product\n",
		"launcher/launcher.go":  "package launcher\n\nimport _ \"os/exec\"\n",
		"lane/lane.go":          "package lane\n\nimport _ \"os/exec\"\n",
		"only_darwin/darwin.go": "//go:build darwin\n\npackage only_darwin\n\nimport _ \"os/exec\"\n",
		"only_linux/linux.go":   "//go:build linux\n\npackage only_linux\n\nimport _ \"os/exec\"\n",
		"clean/clean.go":        "package clean\n",
		DeclarationsPath: `{
    "version": 1,
    "edges": {
        "edged": {"dependencies": ["product"], "why": "its tests read product's product"},
        "lane": {"dependencies": ["product"], "why": "its shards read product's product"}
    },
    "launchers": {
        "launcher": {"runs": ["git"], "why": "runs git alone"},
        "lane": {"runs": ["python3"], "why": "runs its shards under python3"}
    }
}
`,
	}
	for _, directory := range Compiler {
		files[directory+"/package.go"] = "package " + filepath.Base(directory) + "\n"
	}
	root := standIn(test, files)
	compilerMap, mapError := Map(root)
	if mapError != nil {
		test.Fatal(mapError)
	}
	want := map[string][]string{
		"imports":     Compiler,
		"edged":       append(slices.Clone(Compiler), "product"),
		"lane":        {"product"},
		"only_darwin": Compiler,
		"only_linux":  Compiler,
	}
	for _, directory := range Compiler {
		want[directory] = Compiler
	}
	for _, directory := range slices.Sorted(maps.Keys(unitedKeys(want, compilerMap.Packages))) {
		got, generated := compilerMap.Packages[directory]
		wanted, expected := want[directory]
		switch {
		case !expected:
			test.Errorf("%s is in the map, depending on %v, and shouldn't be", directory, got)
		case !generated:
			test.Errorf("%s is missing, want %v", directory, wanted)
		case !slices.Equal(got, wanted):
			test.Errorf("%s depends on %v, want %v", directory, got, wanted)
		}
	}
	launchers := slices.Sorted(maps.Keys(compilerMap.Launchers))
	if !slices.Equal(launchers, []string{"lane", "launcher"}) {
		test.Errorf("launchers %v, want lane and launcher as declared", launchers)
	}
}

// Every declaration says why, and an edge names a directory, so the hand part of the map stays one a reader can check.
// A misspelled field refuses rather than reading as nothing declared. Mutant: the why check dropped (the two rows
// without one pass).
func TestEveryDeclarationSaysWhy(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		content string
		refused string
	}{
		{`{"version": 1, "edges": {"a": {"dependencies": ["b"], "why": "reads b's product"}}}`, ""},
		{`{"version": 1, "edges": {"a": {"dependencies": ["b"], "why": " "}}}`, "the edge of a says no why"},
		{`{"version": 1, "edges": {"a": {"dependencies": [], "why": "reads"}}}`, "the edge of a names no directory"},
		{`{"version": 1, "launchers": {"a": {"runs": ["git"]}}}`, "the launcher a says no why"},
		{`{"version": 1, "launchers": {"a": {"why": "runs git"}}}`, "the launcher a names nothing it runs"},
		{`{"version": 1, "edge": {}}`, "unknown field"},
		{`{"version": 2}`, "version 2, want 1"},
	} {
		_, declarationsError := readDeclarations([]byte(row.content))
		switch {
		case row.refused == "" && declarationsError != nil:
			test.Errorf("%s: refused, %v", row.content, declarationsError)
		case row.refused != "" && declarationsError == nil:
			test.Errorf("%s: taken, want it refused with %q", row.content, row.refused)
		case row.refused != "" && !strings.Contains(declarationsError.Error(), row.refused):
			test.Errorf("%s: refused with %v, want %q", row.content, declarationsError, row.refused)
		}
	}
}
