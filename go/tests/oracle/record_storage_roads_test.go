package oracle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A fixed object never reaches record storage by a road recordStorageView didn't see (#mez92e7, Language's
// probes on #2msw6t8, main 219dbb6e). On each road a write through the record ran adamic_record_define on a
// fixed object: an ASan segmentation fault in map.c's find, where Node prints 1 3. Each now stops at its
// road as not yet, in recordStorageView's words ("fixed objects and records have different storage"): a
// shorthand property (f02), the right of ??=, ||= and &&= (f05, f05b, f05c), and a type argument bound to a
// record constraint, inferred (f07), written (f07b) or written in an instantiation expression (f07c,
// Compiler's pin). f01, a plain assignment, held on main and still stops. The controls, the same roads
// carrying a real record (c1 to c3), lower and agree with Node on release native, sanitized native and the
// JavaScript backend. A stop's .stop file holds its position; the message must start there and carry the
// storage rule's words, so another rule's wording moving never reds this. Mutants:
// go/compiler/lower/record-storage-roads.mutants.md.
func TestRecordStorageRoadsArePinned(test *testing.T) {
	test.Parallel()
	const wall = "(fixed objects and records have different storage; copy explicitly)"
	directory := "go/tests/oracle/testdata/record_storage_roads"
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
			truth := onNode(test, absolute)
			if stop := strings.TrimSpace(string(expected)); stop != "lowers" {
				if loweredError == nil {
					// What the write does once it lowers, so a mutant's red names the fault.
					sanitized, _ := natively(test, program)
					test.Fatalf(
						"lowered, want a stop at %s: Node exit %d %q, sanitized native exit %d %q, stderr %q",
						stop,
						truth.exitCode,
						truth.stdout,
						sanitized.exitCode,
						sanitized.stdout,
						sanitized.stderr,
					)
				}
				got := strings.ReplaceAll(loweredError.Error(), strings.TrimSuffix(absolute, path), "")
				if !strings.HasPrefix(got, stop+": ") || !strings.Contains(got, wall) {
					test.Fatalf("stop: got %q, want one at %s carrying %q", got, stop, wall)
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
	if programs != 11 {
		test.Fatalf("found %d programs, want 11", programs)
	}
}
