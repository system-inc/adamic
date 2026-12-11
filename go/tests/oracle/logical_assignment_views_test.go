package oracle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The right of ??=, ||= and &&= is judged as the right of = is, by every rule that reads a view site
// (#6jq01hc). viewSite took only =, so on main 71869748 a Dog[] went into an Animal[] by each operator and
// a Cat pushed through it was read as a Dog (v02 to v04: Node throws, both backends print on), a readonly
// field went into a writable slot by ??= and a string write faulted natively under ASan (v06), and a
// value hiding a string b went into an optional numeric b by ??= and panicked natively where Node prints
// str1 (v07). Each now stops at the operator's right in its rule's words, as v01 always did with =. v07 and
// v09 (its twin with =) are Adamic.md#shapes.optional-widening-end-state's in .ts (#0b9xqhh): the hidden b crosses as a
// checked view, and the lie stops loudly at the read of opt.b, exit 70 on every backend, where Node prints str1. The
// controls carry an honest value through each operator and agree with Node on release native, sanitized native and
// the JavaScript backend. A stop's .stop file holds its position on the first line and words its message
// must carry on the second; a panic's holds "panics" and the words its panic line carries
// (panicsAtTheRead). Mutants: the logical operators dropped from viewSite
// (go/compiler/lower/record-storage-roads.mutants.md), and v02 to v06 lower again while v07 lowers with no
// view and reads b raw; rule 3300 refusing in .ts again (go/compiler/lower/relation_views.mutants.md), and v07
// and v09 refuse where they want the panic.
// Ruling: Adamic.md#shapes.optional-widening-end-state.
func TestLogicalAssignmentViewsArePinned(test *testing.T) {
	test.Parallel()
	directory := "go/tests/oracle/testdata/logical_assignment_views"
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
			if words, panics := panicsStop(string(expected)); panics {
				if loweredError != nil {
					test.Fatalf("Lower: %v, want it to lower and panic at the read with %q", loweredError, words)
				}
				panicsAtTheRead(test, absolute, program, "", words)
				return
			}
			truth := onNode(test, absolute)
			if stop := strings.TrimSpace(string(expected)); stop != "lowers" {
				position, words, _ := strings.Cut(stop, "\n")
				if loweredError == nil {
					// What the write does once it lowers, so a mutant's red names the fault.
					sanitized, _ := natively(test, program)
					test.Fatalf(
						"lowered, want a stop at %s: Node exit %d %q, sanitized native exit %d %q, stderr %q",
						position,
						truth.exitCode,
						truth.stdout,
						sanitized.exitCode,
						sanitized.stdout,
						sanitized.stderr,
					)
				}
				got := strings.ReplaceAll(loweredError.Error(), strings.TrimSuffix(absolute, path), "")
				if !strings.HasPrefix(got, position+": ") || !strings.Contains(got, words) {
					test.Fatalf("stop: got %q, want one at %s carrying %q", got, position, words)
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
	if programs != 12 {
		test.Fatalf("found %d programs, want 12", programs)
	}
}
