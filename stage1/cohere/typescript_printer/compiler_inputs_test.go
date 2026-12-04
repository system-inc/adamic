package typescript_printer

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/system-inc/adamic/stage1/cohere/typescript_printer/oracles"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/compiler_inputs"
	"github.com/system-inc/adamic/internal/load"
)

// tsprinterCompilerInputs keys the compiler already linked into this test binary.
// The generated Lowering projection excludes tsc's baselines. The guard below
// checks coverage and necessity against this consumer's own three package roots.
var tsprinterCompilerInputs = compiler_inputs.Lowering()

// mutantNativeRecipe are this package's files whose code makes a mutant native: the port the mutations plant into, the
// product and its key, and lowering; the mutations and the build wrapper are in oracles/oracles.go since #2ba0c20.
var mutantNativeRecipe = []string{
	"mutants_test.go",
	"mutant_products_test.go",
	"compiler_inputs_test.go",
	"helpers_test.go",
	"expressions_test.go",
	"oracles/oracles.go",
	"oracles/expression_gate_units.go",
	"oracles/statement_gate_shards.go",
}

// mutantNativeBuildFiles are what a mutant native's lowering and build read, relative to the repository: the compiler
// (tsprinterCompilerInputs), the port's TypeScript, the parser's and the scanner's TypeScript it imports, and the
// recipe. Not cohere whole: its TypeScript submodule is 67,000 files no lowering reads, which a populated tree walked
// for every lookup (#4ycgm2n), while stage1/typescript/scanner, which the parser imports, was missing.
func mutantNativeBuildFiles(test *testing.T) []string {
	test.Helper()
	files := append([]string(nil), tsprinterCompilerInputs...)
	for _, directory := range []string{
		"stage1/cohere/typescript_printer",
		"stage1/typescript/parser",
		"stage1/typescript/scanner",
	} {
		// Reads: *.ts
		// Reads: stage1/typescript/parser/grammar.ts
		// Reads: stage1/typescript/parser/jsx.ts
		// Reads: stage1/typescript/parser/lookahead.ts
		// Reads: stage1/typescript/parser/nodes.ts
		// Reads: stage1/typescript/parser/parser.ts
		// Reads: stage1/typescript/parser/statements.ts
		// Reads: stage1/typescript/scanner/characters.ts
		// Reads: stage1/typescript/scanner/scanner.ts
		// Reads: stage1/typescript/scanner/tokens.ts
		// Reads: stage1/typescript/parser/*
		entries, readDirectoryError := os.ReadDir(filepath.Join(oracles.Repository, directory))
		if readDirectoryError != nil {
			test.Fatal(readDirectoryError)
		}
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".ts") {
				files = append(files, directory+"/"+entry.Name())
			}
		}
	}
	for _, file := range mutantNativeRecipe {
		files = append(files, "stage1/cohere/typescript_printer/"+file)
	}
	return files
}

// A mutant native's key names everything its build reads. The compiler's side: every in-repository package
// internal/load, internal/lower and internal/native link, and each module file pinning one, is under
// tsprinterCompilerInputs, and each of its entries is needed. The TypeScript side: every source file the loader reads
// for each entry a mutation plants into is in mutantNativeBuildFiles. Mutants: stage1/typescript/scanner dropped from
// the build files (the scanner the parser imports goes unkeyed); a compiler input dropped (a gap the guard names).
func TestMutantNativeInputsCoverWhatItReads(test *testing.T) {
	test.Parallel()
	root, absolutePathError := filepath.Abs(oracles.Repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	// The central exact-output guard alone compares this snapshot with live links.
	linked, inputsForError := compiler_inputs.InputsFor(
		[]string{"./internal/load", "./internal/lower", "./internal/native"},
	)
	if inputsForError != nil {
		test.Fatal(inputsForError)
	}
	needed := map[string]bool{}
	for _, input := range linked {
		needed[input] = true
	}
	inside := func(path string) (string, bool) {
		relative, relativePathError := filepath.Rel(root, path)
		return filepath.ToSlash(
			relative,
		), relativePathError == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
	}
	declared := mutantNativeBuildFiles(test)
	if gaps := compilerInputGaps(declared, needed); len(gaps) > 0 {
		test.Fatalf("mutant natives' key misses compiler inputs: %s", strings.Join(gaps, ", "))
	}
	// tsc whole can't come back: no declared input may hold the submodule's 48,000 baselines.
	for _, input := range tsprinterCompilerInputs {
		if baselines := "cohere/libraries/typescript_go/tsc/testdata"; baselines == input ||
			strings.HasPrefix(baselines, input+"/") {
			test.Fatalf("compiler input %s holds %s, which no compiler links", input, baselines)
		}
	}
	for index, dropped := range tsprinterCompilerInputs {
		planted := append(
			append([]string(nil), tsprinterCompilerInputs[:index]...),
			tsprinterCompilerInputs[index+1:]...,
		)
		if len(compilerInputGaps(planted, needed)) == 0 {
			test.Fatalf("dropping %s leaves no gap: it keys nothing the compiler links", dropped)
		}
	}
	read := map[string]bool{}
	for _, change := range oracles.Mutations {
		if read[change.Entry] {
			continue
		}
		read[change.Entry] = true
		program, loadError := load.Load([]string{filepath.Join(root, "stage1/cohere/typescript_printer", change.Entry)})
		if loadError != nil {
			test.Fatalf("%s: %v", change.Entry, loadError)
		}
		// Every source the checked program holds, its imports' imports included. A bundled library
		// (bundled:///libs/...) and the prelude (/adamic-prelude, internal/load's go:embed) are compiled into the
		// binary, so the compiler inputs key them; any other must be a repository file the key names.
		sources, compiledIn := map[string]bool{}, 0
		for _, file := range program.CompilerProgram().GetSourceFiles() {
			name := string(file.FileName())
			if strings.HasPrefix(name, "bundled://") || strings.HasPrefix(name, "/adamic-prelude/") {
				compiledIn++
				continue
			}
			relative, ok := inside(name)
			if !ok {
				test.Fatalf("%s reads %s, outside the repository", change.Entry, name)
			}
			sources[relative] = true
		}
		if gaps := compilerInputGaps(declared, sources); len(gaps) > 0 {
			test.Fatalf(
				"lowering %s reads files the mutant natives' key misses: %s",
				change.Entry,
				strings.Join(gaps, ", "),
			)
		}
		test.Logf(
			"%s: %d repository source files, each keyed, and %d compiled in",
			change.Entry,
			len(sources),
			compiledIn,
		)
	}
	test.Logf(
		"%d compiler directories and module files covered; each of %d declared compiler inputs needed",
		len(needed),
		len(tsprinterCompilerInputs),
	)
}

// A mutant native's key moves with the scanner the parser imports and stands still for cohere's TypeScript submodule,
// which no lowering reads: a stand-in tree holds every declared input, the scanner's first source is edited by one
// byte, then a submodule file. Keying builds nothing. Mutant: stage1/typescript/scanner dropped from
// mutantNativeBuildFiles (the scanner edit keeps the key, as it did under the old cohere-wide key).
func TestMutantNativeKeyMovesWithTheScanner(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	write := func(name, content string) {
		test.Helper()
		path := filepath.Join(root, filepath.FromSlash(name))
		if createDirectoryError := os.MkdirAll(filepath.Dir(path), 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		if writeError := os.WriteFile(path, []byte(content), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	declared := mutantNativeBuildFiles(test)
	scanner := ""
	for _, name := range declared {
		if filepath.Ext(name) == "" {
			// A declared directory: one source inside it stands for the package.
			write(name+"/source.go", name)
			continue
		}
		write(name, name)
		if scanner == "" && strings.HasPrefix(name, "stage1/typescript/scanner/") {
			scanner = name
		}
	}
	if scanner == "" {
		test.Fatal("mutant natives' key names no scanner source, though the parser imports it")
	}
	write("cohere/libraries/typescript_go/README.md", "submodule")
	key := func() string {
		test.Helper()
		key, keyError := build_cache.Key(root, build_cache.Inputs{Name: "mutant native probe", Files: declared})
		if keyError != nil {
			test.Fatal(keyError)
		}
		return key
	}
	before := key()
	write("cohere/libraries/typescript_go/README.md", "submodule, edited")
	if key() != before {
		test.Fatal("an edit under cohere/libraries/typescript_go, which no lowering reads, moved the key")
	}
	write(scanner, scanner+"!")
	if key() == before {
		test.Fatalf("a one-byte edit to %s kept the key", scanner)
	}
	test.Logf("%s moves the key; cohere/libraries/typescript_go doesn't", scanner)
}

// compilerInputGaps returns the needed paths no declared path holds, sorted.
func compilerInputGaps(declared []string, needed map[string]bool) []string {
	var gaps []string
	for path := range needed {
		covered := false
		for _, file := range declared {
			if path == file || strings.HasPrefix(path, file+"/") {
				covered = true
				break
			}
		}
		if !covered {
			gaps = append(gaps, path)
		}
	}
	sort.Strings(gaps)
	return gaps
}
