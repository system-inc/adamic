package compiler_inputs

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	// The compiler's packages, linked so a change to anything they import selects this test wherever selection follows
	// Go's import graph: a cohere bump that adds a package to the link set then fails here, not at the next full run.
	_ "github.com/system-inc/adamic/go/compiler/javascript"
	_ "github.com/system-inc/adamic/go/compiler/load"
	_ "github.com/system-inc/adamic/go/compiler/lower"
	_ "github.com/system-inc/adamic/go/compiler/native"
)

// The compiler's packages: the loader, lowering, the native build and the JavaScript emission a port is lowered and
// built through.
var compiler = []string{"./go/compiler/load", "./go/compiler/lower", "./go/compiler/native", "./go/compiler/javascript"}

// Lowering is what the compiler links, no more: every in-repository package go list says the compiler's packages
// depend on, and go.work, which picks the modules, is under an entry; every entry is needed, so dropping any leaves a
// gap; and none holds
// libraries/cohere/libraries/typescript_go/tsc/testdata, the submodule's 48,000 baselines, so tsc whole can't come
// back. The committed table must equal the generator's output, so a hand edit (an entry dropped, added or reordered)
// reds here first. Mutants: a link-only cohere import (the table is stale until regenerated, and then every consumer's
// guard passes with it), and libraries/cohere/libraries/typescript_go/tsc whole added (it holds the baselines).
func TestLoweringIsWhatTheCompilerLinks(test *testing.T) {
	test.Parallel()
	root, absolutePathError := filepath.Abs(filepath.Join("..", "..", ".."))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	table, generateError := Generate(root)
	if generateError != nil {
		test.Fatal(generateError)
	}
	committed, readError := os.ReadFile("compilerinputs_table.go")
	if readError != nil {
		test.Fatal(readError)
	}
	if !bytes.Equal(committed, table) {
		test.Fatal("compiler input table is stale; run go run ./go/compiler/compiler_inputs/generate")
	}
	linked, modules, deriveError := Derive(root, compiler)
	if deriveError != nil {
		test.Fatal(deriveError)
	}
	if !slices.Equal(LoweringModules(), modules) {
		test.Fatalf("LoweringModules is %q, and the compiler reaches %q", LoweringModules(), modules)
	}
	needed := map[string]bool{}
	for _, input := range linked {
		needed[input] = true
	}
	declared := Lowering()
	if missing := gaps(declared, needed); len(missing) > 0 {
		test.Fatalf("Lowering misses what the compiler links: %s", strings.Join(missing, ", "))
	}
	for _, input := range declared {
		if baselines := "libraries/cohere/libraries/typescript_go/tsc/testdata"; baselines == input ||
			strings.HasPrefix(baselines, input+"/") {
			test.Fatalf("Lowering's %s holds %s, which no compiler links", input, baselines)
		}
	}
	for index, dropped := range declared {
		rest := append(append([]string(nil), declared[:index]...), declared[index+1:]...)
		if len(gaps(rest, needed)) == 0 {
			test.Fatalf("dropping %s from Lowering leaves no gap: it names nothing the compiler links", dropped)
		}
	}
	test.Logf(
		"%d linked directories and module files, each under one of Lowering's %d entries, each entry needed",
		len(needed),
		len(declared),
	)
}

// No generated set or projection names a go.mod or a go.sum (#xywf356, plan 5.6): a key holds the modules a set
// reaches by their entries, from the module list beside it, which names every non-main module the compiler reaches
// and no main one. Mutant: Derive keeping each module's go.mod and go.sum, red here on the regenerated table and in
// TestLoweringIsWhatTheCompilerLinks on the committed one.
func TestNoGeneratedSetNamesAGoModOrAGoSum(test *testing.T) {
	test.Parallel()
	sets := map[string][]string{
		"lowering":       Lowering(),
		"markdownblocks": Markdownblocks(),
		"admission":      Admission(),
	}
	for index, set := range generatedInputs {
		sets[fmt.Sprintf("generated set %d", index)] = set.inputs
		if len(set.modules) == 0 {
			test.Errorf("generated set %d names no module", index)
		}
	}
	for name, paths := range sets {
		for _, path := range paths {
			if base := filepath.Base(path); base == "go.mod" || base == "go.sum" {
				test.Errorf("%s names %s, which its modules' entries stand for", name, path)
			}
		}
	}
	for name, modules := range map[string][]string{
		"lowering":       LoweringModules(),
		"markdownblocks": MarkdownblocksModules(),
		"admission":      AdmissionModules(),
	} {
		if !slices.Contains(modules, "golang.org/x/sys") || slices.Contains(modules, "github.com/system-inc/adamic") {
			test.Errorf("%s's modules %q don't name golang.org/x/sys, or name the main module", name, modules)
		}
	}
}

// A caller's appends to Lowering never reach the list another caller gets.
func TestLoweringIsACopy(test *testing.T) {
	test.Parallel()
	first := Lowering()
	first[0] = "changed"
	if Lowering()[0] == "changed" {
		test.Fatal("a change to one caller's Lowering reached the next caller's")
	}
}

// gaps returns the needed paths no declared path holds, sorted.
func gaps(declared []string, needed map[string]bool) []string {
	var missing []string
	for path := range needed {
		covered := false
		for _, file := range declared {
			if path == file || strings.HasPrefix(path, file+"/") {
				covered = true
				break
			}
		}
		if !covered {
			missing = append(missing, path)
		}
	}
	sort.Strings(missing)
	return missing
}

// Each consumer receives its own slice, including when roots are reordered.
// Mutating one key's input list must never change another key's inputs.
func TestGeneratedInputsAreCopies(test *testing.T) {
	test.Parallel()
	for _, projection := range []func() []string{Markdownblocks, Admission} {
		first := projection()
		original := first[0]
		first[0] = "changed"
		if projection()[0] != original {
			test.Fatal("a caller changed a generated projection")
		}
	}
	roots := []string{"./go/compiler/native", "./go/compiler/lower", "./go/compiler/load"}
	first, inputsForError := InputsFor(roots)
	if inputsForError != nil {
		test.Fatal(inputsForError)
	}
	original := first[0]
	first[0] = "changed"
	next, inputsForError := InputsFor([]string{"./go/compiler/load", "./go/compiler/lower", "./go/compiler/native"})
	if inputsForError != nil {
		test.Fatal(inputsForError)
	}
	if next[0] != original {
		test.Fatal("a caller changed a generated dependency set")
	}
	if _, inputsForError := InputsFor([]string{"./not-generated"}); inputsForError == nil {
		test.Fatal("unknown roots borrowed another root set")
	}
}
