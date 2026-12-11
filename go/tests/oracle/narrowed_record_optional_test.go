package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

// A record's value the checker narrowed present (r["k"] = []) and a call then deleted (clear, which
// TypeScript's narrowing doesn't see) is read under ?. as missing on Node, undefined. records.go wrapped
// that read in a Defined, a TypeError thrown before the ?. tested anything, so a catch took a branch Node
// never takes: caught where Node prints undefined, both exiting 0 (#70kdt66, J-xgt44wh at main 89614cc0).
// Each stop_ program is that read under a ?. in one form, a property, a library call, a push, an element,
// a chain, a template, an if and a try, and a number's toFixed (stop_scalar.ts, whose Unwrap would stop
// where Node reads undefined), and it's NotYet at compile time now, a loud stop where the catchable throw
// was. The same read in parentheses in a try (stop_try_paren_length.ts) is one of them since #grc95d6,
// whose fix judges the access inside the parentheses, where this stop finds it. Each agree_ program is a control held
// to Node on release, sanitized native and JavaScript: a key never narrowed, whose read is a maybe the ?. tests; a
// plain read after the delete, where Node throws too and both catch it; and a narrowed key still present.
// Ruling: Adamic.md#narrowing.narrowed-record-optional-operand.
func TestNarrowedRecordReadUnderOptional(test *testing.T) {
	test.Parallel()
	directory := "go/tests/oracle/testdata/narrowed_record_optional"
	entries, readDirectoryError := os.ReadDir(filepath.Join(repository, directory))
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	stops, controls := 0, 0
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) != ".ts" {
			continue
		}
		stop := strings.HasPrefix(entry.Name(), "stop_")
		if stop {
			stops++
		} else {
			controls++
		}
		test.Run(entry.Name(), func(test *testing.T) {
			test.Parallel()
			absolute, absolutePathError := filepath.Abs(filepath.Join(repository, directory, entry.Name()))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := onNode(test, absolute)
			if truth.exitCode != 0 || len(truth.stderr) != 0 || !strings.HasSuffix(string(truth.stdout), "\n") {
				test.Fatalf("source Node: exit %d stdout %q stderr %q", truth.exitCode, truth.stdout, truth.stderr)
			}
			program, loweredError := lowered(test, absolute)
			if stop {
				var notYet *lower.NotYet
				if !errors.As(loweredError, &notYet) ||
					!strings.Contains(loweredError.Error(), "a record's value narrowed present and read under ?.") {
					test.Fatalf("want the narrowed record read under ?. NotYet, got %v", loweredError)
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
	if stops != 10 || controls != 3 {
		test.Fatalf("%d stop and %d control programs in %s, want 10 and 3", stops, controls, directory)
	}
}
