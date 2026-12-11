package oracle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An array literal a binding is inferred from, bound to a constraint that declares nothing to read
// through ({}, object or unknown), is judged whole as its type (judgeBoundArray, #x856a4v): the
// constraint has no element type, and needs none, since nothing read through it can hide a field or
// widen a slot through an element. e01 is tsc's builder.ts append(x, [fileId, ...]) over core.ts's
// append<T extends {}> overloads, a [number, string] into a [number, string][] | undefined; e02 a fresh
// object literal element under the same {}; e04 an unknown constraint; e05 an object constraint. Each
// lowers and agrees with Node on release, sanitized native and JavaScript. e03 is a constraint that
// declares something, { readonly 0: Options }, handed [narrow], whose element hides Options'
// overrideImportMode, which the body reads: it keeps the fail-closed stop. Each program's stop is pinned
// in its .stop file as generic_body_rigid's are (pinnedStop), or "lowers".
// go/compiler/lower/bound-array-empty-constraint.mutants.md has the mutant.
func TestBoundArrayEmptyConstraint(test *testing.T) {
	test.Parallel()
	directory := "go/tests/oracle/testdata/bound_array_empty_constraint"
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
			program, loweredError := lowered(test, absolute)
			if stop := strings.TrimSpace(string(expected)); stop != "lowers" {
				if loweredError == nil {
					test.Fatalf("%s lowered, want %q", entry.Name(), stop)
				}
				if got := pinnedStop(loweredError, strings.TrimSuffix(absolute, path)); got != stop {
					test.Fatalf("stop: got %q, want %q", got, stop)
				}
				return
			}
			if loweredError != nil {
				test.Fatalf("Lower: %s", pinnedStop(loweredError, strings.TrimSuffix(absolute, path)))
			}
			truth := onNode(test, absolute)
			if truth.exitCode != 0 || len(truth.stderr) != 0 {
				test.Fatalf("%s source Node: exit %d stderr %q", entry.Name(), truth.exitCode, truth.stderr)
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
						"%s %s: %s: Node %q, %s %q",
						entry.Name(),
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
	if programs != 10 {
		test.Fatalf("found %d programs, want 10", programs)
	}
}
