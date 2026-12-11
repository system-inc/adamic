package main

import (
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/compiler_inputs"

	// The lowering companion's packages, linked so a change to anything they import selects this test wherever
	// selection follows Go's import graph: a cohere bump that adds a package to the closure then fails here.
	_ "github.com/system-inc/adamic/go/compiler/load"
	_ "github.com/system-inc/adamic/go/compiler/lower"
)

// The packages admission-lower runs: go/command/adamic's compile (with its check) calls the loader and the lowerer and
// stops, so the C emitter and the JavaScript backend it also links can't move an admission set.
var lowering = []string{"./go/compiler/load", "./go/compiler/lower"}

// compiler_inputs.Admission, the admission projection go/compiler/compiler_inputs/compilerinputs_table.go holds, is
// what the lowering companion links, no more: every in-repository package go list says go/compiler/load and
// go/compiler/lower depend on, go/command/adamic (whose compile and check the adapter calls), and each module file
// pinning one (with its go.sum, and go.work, which picks the modules), is under an entry; every entry is needed, so
// dropping any leaves a gap; and the list is sorted, once each. It's read live, so no committed copy of it can go stale
// (#w5zzdjp). Mutants, in the table's admission list: go/compiler/ir dropped (the gap is named), go/compiler/native
// added (it names nothing the companion's lowering links).
func TestInputsAreWhatTheLoweringCompanionLinks(test *testing.T) {
	test.Parallel()
	declared := compiler_inputs.Admission()
	if len(declared) == 0 {
		test.Fatal("the admission projection is empty")
	}
	if !sort.StringsAreSorted(declared) {
		test.Fatal("the admission projection is not sorted")
	}
	for index, input := range declared {
		if input == "" ||
			strings.TrimSpace(input) != input ||
			filepath.IsAbs(input) ||
			filepath.ToSlash(filepath.Clean(input)) != input {
			test.Fatalf("the admission projection's entry %d, %q, is not a clean repository path", index+1, input)
		}
		if index > 0 && declared[index-1] == input {
			test.Fatalf("the admission projection names %s twice", input)
		}
	}
	// The central exact-output guard holds this snapshot to live go list results.
	// Here both directions hold the file to its own lowering companion's roots.
	linked, inputsForError := compiler_inputs.InputsFor(lowering)
	if inputsForError != nil {
		test.Fatal(inputsForError)
	}
	needed := map[string]bool{"go/command/adamic": true}
	for _, input := range linked {
		needed[input] = true
	}
	if missing := uncovered(declared, needed); len(missing) > 0 {
		test.Fatalf(
			"the admission projection misses what the lowering companion links: %s",
			strings.Join(missing, ", "),
		)
	}
	for index, dropped := range declared {
		rest := append(append([]string(nil), declared[:index]...), declared[index+1:]...)
		if len(uncovered(rest, needed)) == 0 {
			test.Fatalf(
				"dropping %s from the admission projection leaves no gap: it names nothing the lowering companion links",
				dropped,
			)
		}
	}
	test.Logf(
		"%d linked directories and module files, each under one of the admission projection's %d entries, each entry needed",
		len(needed),
		len(declared),
	)
}

// uncovered returns the needed paths no declared path holds, sorted.
func uncovered(declared []string, needed map[string]bool) []string {
	var missing []string
	for path := range needed {
		covered := false
		for _, input := range declared {
			if path == input || strings.HasPrefix(path, input+"/") {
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
