package oracle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An inferred binding whose type parameter is nested in its parameter's type is judged against the
// constraint as itself, and the argument against its parameter at the resolved binding, by the argument
// site (#c4vhbep). combine is tsc's core.ts:966 shape standalone (append's overloads, tsc's isArray),
// with T a number, a string and an object. add is Compiler's, add<T>(to: T[], value: T) handed a Dog[]
// and an Animal, T inferred and written. p01 to p03 are Language's: a T nested beside { kind: string }
// in an array, a Map's value and a field, which the body may honestly write { kind: "other" } into, and
// p04 is her control, keepFirst<T>(to: T[]) pushing its own to[0] back. add_structural (add over
// interfaces, so no nominal rule) and p05 (p01 with T unconstrained, so no binding is judged) are the
// rows only the argument site can refuse. Each program's whole stop is
// pinned in its .stop file, or "lowers", and a lowering one is held to Node on release, sanitized native
// and JavaScript. Mutants: go/compiler/lower/generic-body-rigid.mutants.md.
// Ruling: Adamic.md#classes.generic-body-proof.
func TestInferredBindingNestedTypeParameter(test *testing.T) {
	test.Parallel()
	directory := "go/tests/oracle/testdata/inferred_binding"
	entries, readDirectoryError := os.ReadDir(filepath.Join(repository, directory))
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	programs := 0
	for _, entry := range entries {
		if extension := filepath.Ext(entry.Name()); extension != ".a" && extension != ".ts" {
			continue
		}
		programs++
		test.Run(entry.Name(), func(test *testing.T) {
			test.Parallel()
			path := filepath.Join(directory, entry.Name())
			absolute, absolutePathError := filepath.Abs(filepath.Join(repository, path))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			expected, readError := os.ReadFile(absolute + ".stop")
			if readError != nil {
				test.Fatal(readError)
			}
			truth := onNode(test, absolute)
			if truth.exitCode != 0 || len(truth.stderr) != 0 {
				test.Fatalf("source Node: exit %d stderr %q", truth.exitCode, truth.stderr)
			}
			program, loweredError := lowered(test, absolute)
			if stop := strings.TrimSpace(string(expected)); stop != "lowers" {
				if loweredError == nil {
					test.Fatalf("lowered, want %q", stop)
				}
				if got := strings.ReplaceAll(
					loweredError.Error(),
					strings.TrimSuffix(absolute, path),
					"",
				); got != stop {
					test.Fatalf("stop: got %q, want %q", got, stop)
				}
				return
			}
			if loweredError != nil {
				test.Fatalf("Lower: %v", loweredError)
			}
			sanitized, _ := natively(test, program)
			for _, backend := range []struct {
				name string
				got  run
			}{
				{"release", released(test, program)},
				{"sanitized", sanitized},
				{"JavaScript", onJavaScriptBackend(test, program)},
			} {
				if difference := disagreement(truth, backend.got); difference != "" {
					test.Fatalf(
						"%s: %s: Node %q, %s %q",
						backend.name,
						difference,
						truth.stdout,
						backend.name,
						backend.got.stdout,
					)
				}
			}
		})
	}
	// A program lost from the directory must fail here, not shrink the walk.
	if programs != 22 {
		test.Fatalf("found %d programs, want 22", programs)
	}
}
