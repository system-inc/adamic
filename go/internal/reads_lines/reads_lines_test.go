package reads_lines

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/internal/apple_imports"
	"github.com/system-inc/adamic/go/internal/reads_lines/reads_comment"
)

// The tree's executors.txt holds exactly the lines its comments make, so a comment added, moved or deleted without
// its line, or a line written by hand, is red here with the command that writes it.
func TestTheReadsLinesAreGenerated(test *testing.T) {
	test.Parallel()
	// Reads: *.go
	// Reads paths: *go.mod
	// go/build lists the folder of every Go file that holds a comment, and any package can gain one.
	// Reads paths: go/*
	// go/build opens a header beside a package's Go files for its build constraint, as it lists the package.
	// Reads: go/compiler/bridge/typescript_go/tsgo.h
	// Reads: go/command/steward/policy/executors.txt
	// A comment can name any program of the tree, and what a program imports is read from it.
	// Reads: *.a
	// Reads: *.ts
	root, absolutePathError := filepath.Abs(filepath.Join("..", "..", ".."))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	generated, generateError := Generate(root, apple_imports.OnDisk(root).Files)
	if generateError != nil {
		test.Fatal(generateError)
	}
	committed, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(ExecutorsPath)))
	if readError != nil {
		test.Fatal(readError)
	}
	if !bytes.Equal(committed, generated) {
		test.Fatalf(
			"%s isn't what the // Reads comments make; run go run ./go/internal/reads_lines/cmd/reads_lines -write at "+
				"the repository's root and commit the file:\n%s",
			ExecutorsPath,
			strings.Join(lineDifferences(committed, generated), "\n"),
		)
	}
	test.Logf("%d lines, as generated", strings.Count(string(generated), "\n"))
}

// lineDifferences are the lines only one of the two files holds, each marked with the side that holds it.
func lineDifferences(committed, generated []byte) []string {
	committedLines := strings.Split(string(committed), "\n")
	generatedLines := strings.Split(string(generated), "\n")
	var differences []string
	for _, line := range committedLines {
		if !slices.Contains(generatedLines, line) {
			differences = append(differences, "committed only: "+line)
		}
	}
	for _, line := range generatedLines {
		if !slices.Contains(committedLines, line) {
			differences = append(differences, "generated only: "+line)
		}
	}
	if len(differences) == 0 {
		differences = append(differences, "the same lines in another order")
	}
	return differences
}

// A stand-in repository: each form writes its own line, owned by the nearest package directory, and nothing else
// declares. A directory the gate's platform builds no file of (a //go:build ignore file, a darwin file) is no
// package, so its comments are its parent's; a comment under testdata, a nested module or an underscore directory,
// or in a file that isn't Go, writes nothing; the root owns its own files; and a glob two files declare is one line.
// Mutant: a line written without its mode word reads as a content read, and this test reds on the paths and
// generated lines.
func TestEveryFormBecomesTheLineOfItsNearestPackage(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	files := map[string]string{
		"go.mod":    "module example.com/standin\n\ngo 1.24\n",
		"rooted.go": "package standin\n\n// Reads: rooted.txt\nconst rooted = 1\n",
		"reader/reader_test.go": "package reader\n\n" +
			"// Reads: go/internal/*.go\n" +
			"// Reads paths: go/compiler/native_runtime/*\n" +
			"// Reads generated: go/command/steward/policy/generated.json\n" +
			"const quoted = `\n// Reads: inside/a/string.go\n`\n\n" +
			"/* Reads: in/a/block.go */\n" +
			"// Reads: two globs.go\n" +
			"// The test Reads: words/before.go\n" +
			"const reader = 1\n",
		"reader/second_test.go":        "package reader\n\n// Reads: go/internal/*.go\nconst second = 1\n",
		"reader/helper/helper.go":      "//go:build ignore\n\npackage helper\n\n// Reads: helper/ignored.txt\n",
		"reader/apple/apple_darwin.go": "package apple\n\n// Reads: apple/darwin.txt\n",
		"reader/testdata/fixture.go":   "package fixture\n\n// Reads: fixture/never.txt\n",
		"reader/README.md":             "// Reads: readme/never.txt\n",
		"nested/go.mod":                "module example.com/nested\n\ngo 1.24\n",
		"nested/nested.go":             "package nested\n\n// Reads: nested/never.txt\n",
		"_hidden/hidden.go":            "package hidden\n\n// Reads: hidden/never.txt\n",
	}
	var paths []string
	for name, text := range files {
		file := filepath.Join(root, filepath.FromSlash(name))
		if makeError := os.MkdirAll(filepath.Dir(file), 0o755); makeError != nil {
			test.Fatal(makeError)
		}
		if writeError := os.WriteFile(file, []byte(text), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		paths = append(paths, name)
	}
	slices.Sort(paths)
	lines, linesError := linesOf(root, paths, nil)
	if linesError != nil {
		test.Fatal(linesError)
	}
	var written []string
	for _, line := range lines {
		written = append(written, line.String())
	}
	want := []string{
		"reads . rooted.txt",
		"reads reader apple/darwin.txt",
		"reads reader go/command/steward/policy/generated.json generated",
		"reads reader go/compiler/native_runtime/* paths",
		"reads reader go/internal/*.go",
		"reads reader helper/ignored.txt",
	}
	if !slices.Equal(written, want) {
		test.Errorf("lines:\n%s\nwant:\n%s", strings.Join(written, "\n"), strings.Join(want, "\n"))
	}
}

// An imports comment makes a line for its glob and one for each file outside it that its programs' imports lead to,
// however deep: far.a and what far.a imports. It makes none for near.a, which the glob matches, for held.a, which
// another glob of the package holds, or for never.a, which only a note spells an import of.
// guarded.a's one other glob is a guard test's alone, which leaves the consumers' keys, so it has its own line.
// Mutants: a file another glob holds written too, and common/held.a is; a guard test's glob taken to hold a product
// test's file, and shared/guarded.a is missing; the glob's own line left out, and the programs are; every file read as
// a program, and never.a is written.
func TestAnImportsCommentDeclaresWhatItsProgramsImport(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	files := map[string]string{
		"go.mod": "module example.com/standin\n\ngo 1.24\n",
		"reader/reader_test.go": "package reader\n\nimport \"testing\"\n\n" +
			"func TestProduct_Loads(test *testing.T) {\n" +
			"\t// Reads imports: oracle/testdata/*\n\t// Reads: common/*\n}\n\n" +
			"func TestGuard(test *testing.T) {\n\t// Reads: shared/*\n}\n",
		"oracle/testdata/main.a": "import { near } from './near.a';\nimport { far } from '../../host/far.a';\n" +
			"import { held } from '../../common/held.a';\nimport { guarded } from '../../shared/guarded.a';\n",
		"oracle/testdata/near.a":   "export const near = 1;\n",
		"oracle/testdata/notes.md": "import { never } from '../../host/never.a';\n",
		"host/far.a":               "import { deep } from './deep.a';\nexport const far = deep;\n",
		"host/deep.a":              "export const deep = 1;\n",
		"host/never.a":             "export const never = 1;\n",
		"common/held.a":            "export const held = 1;\n",
		"shared/guarded.a":         "export const guarded = 1;\n",
	}
	for name, text := range files {
		file := filepath.Join(root, filepath.FromSlash(name))
		if makeError := os.MkdirAll(filepath.Dir(file), 0o755); makeError != nil {
			test.Fatal(makeError)
		}
		if writeError := os.WriteFile(file, []byte(text), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	lines, linesError := linesOf(root, slices.Sorted(maps.Keys(files)), apple_imports.OnDisk(root).Files)
	if linesError != nil {
		test.Fatal(linesError)
	}
	want := "reads reader common/*\nreads reader host/deep.a\nreads reader host/far.a\n" +
		"reads reader oracle/testdata/*\nreads reader shared/*\nreads reader shared/guarded.a\n" +
		"guard-only reader shared/*\n"
	if written := string(Render(nil, lines)); written != want {
		test.Errorf("lines:\n%s\nwant:\n%s", written, want)
	}
}

// Render keeps every line that isn't a reads line where it was, a blank one and a last one with no newline included,
// and puts the generated lines after them in place of the old ones.
func TestRenderKeepsTheOtherLinesAndReplacesTheReadsLines(test *testing.T) {
	test.Parallel()
	existing := "# The reads lines are generated.\nreads old a.txt\nmode guard\n\n  reads old b.txt paths\n# last"
	lines := []Line{
		{Package: "new", Declaration: reads_comment.Declaration{Mode: reads_comment.Contents, Glob: "c.txt"}},
		{Package: "new", Declaration: reads_comment.Declaration{Mode: reads_comment.Paths, Glob: "d/*"}},
	}
	want := "# The reads lines are generated.\nmode guard\n\n# last\nreads new c.txt\nreads new d/* paths\n"
	if rendered := string(Render([]byte(existing), lines)); rendered != want {
		test.Errorf("rendered:\n%s\nwant:\n%s", rendered, want)
	}
	if rendered := string(Render(nil, lines)); rendered != "reads new c.txt\nreads new d/* paths\n" {
		test.Errorf("rendered from no file:\n%s", rendered)
	}
}
