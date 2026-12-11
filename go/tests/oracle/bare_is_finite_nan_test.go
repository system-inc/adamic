package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

// The global isNaN and isFinite on a number are Number.isNaN and Number.isFinite, and lower as those do, through
// numberCall, one NumberCall on both backends (#8dytqgc). numbers.a calls both on NaN, plus and minus Infinity, 0,
// -0 and a finite double, and on a 0/0 and a 1/-0 made at run time, and agrees with Node on release, sanitized
// native and the JavaScript backend. On anything else JavaScript coerces the argument first, as Number(x) does, so
// isNaN('x') is true where Number.isNaN('x') is false, but lib types their parameter number, so the checker lets
// only a value typed any through, and any_argument.ts shows that refused where it's read, before the call is
// lowered: its .refused holds the refusal whole, as ambient_refused's do. value_read.ts reads isNaN as a value, not
// a call, and keeps the stop it had before, pinned in its .stop by kind, place and words, with its .pending naming
// the task that lifts it. numbers.a's .stop says "lowers". bare_is_finite_nan.mutants.md has the mutant.
func TestBareIsFiniteAndIsNaN(test *testing.T) {
	test.Parallel()
	directory := "go/tests/oracle/testdata/bare_is_finite_nan"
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
			root := strings.TrimSuffix(absolute, path)
			if refusal, readError := os.ReadFile(
				strings.TrimSuffix(absolute, filepath.Ext(absolute)) + ".refused",
			); readError == nil {
				_, loweredError := lowered(test, absolute)
				var refused *lower.Refused
				if !errors.As(loweredError, &refused) {
					test.Fatalf("%s: got %v, want the refusal %q", entry.Name(), loweredError, refusal)
				}
				if got, want := strings.ReplaceAll(
					refused.Error(),
					root,
					"",
				), strings.TrimSpace(string(refusal)); got != want {
					test.Fatalf("refusal: got %q, want %q", got, want)
				}
				return
			}
			expected, readError := os.ReadFile(absolute + ".stop")
			if readError != nil {
				test.Fatal(readError)
			}
			program, loweredError := lowered(test, absolute)
			if stop := strings.TrimSpace(string(expected)); stop != "lowers" {
				var notYet *lower.NotYet
				if !errors.As(loweredError, &notYet) {
					test.Fatalf("%s: got %v, want %q", entry.Name(), loweredError, stop)
				}
				if got := "NotYet " + strings.TrimPrefix(notYet.Where, root) + ": " + notYet.What; got != stop {
					test.Fatalf("stop: got %q, want %q", got, stop)
				}
				return
			}
			if loweredError != nil {
				test.Fatalf("Lower: %s", pinnedStop(loweredError, root))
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
	if programs != 3 {
		test.Fatalf("found %d programs, want 3", programs)
	}
}
