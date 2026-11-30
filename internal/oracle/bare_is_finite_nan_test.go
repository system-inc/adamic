package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/lower"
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
func TestBareIsFiniteAndIsNaN(t *testing.T) {
	t.Parallel()
	directory := "internal/oracle/testdata/bare_is_finite_nan"
	entries, err := os.ReadDir(filepath.Join(repository, directory))
	if err != nil {
		t.Fatal(err)
	}
	programs := 0
	for _, entry := range entries {
		if extension := filepath.Ext(entry.Name()); extension != ".a" && extension != ".ts" {
			continue
		}
		programs++
		t.Run(entry.Name(), func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(directory, entry.Name())
			absolute, err := filepath.Abs(filepath.Join(repository, path))
			if err != nil {
				t.Fatal(err)
			}
			root := strings.TrimSuffix(absolute, path)
			if refusal, err := os.ReadFile(strings.TrimSuffix(absolute, filepath.Ext(absolute)) + ".refused"); err == nil {
				_, err = lowered(t, absolute)
				var refused *lower.Refused
				if !errors.As(err, &refused) {
					t.Fatalf("%s: got %v, want the refusal %q", entry.Name(), err, refusal)
				}
				if got, want := strings.ReplaceAll(refused.Error(), root, ""), strings.TrimSpace(string(refusal)); got != want {
					t.Fatalf("refusal: got %q, want %q", got, want)
				}
				return
			}
			expected, err := os.ReadFile(absolute + ".stop")
			if err != nil {
				t.Fatal(err)
			}
			program, err := lowered(t, absolute)
			if stop := strings.TrimSpace(string(expected)); stop != "lowers" {
				var notYet *lower.NotYet
				if !errors.As(err, &notYet) {
					t.Fatalf("%s: got %v, want %q", entry.Name(), err, stop)
				}
				if got := "NotYet " + strings.TrimPrefix(notYet.Where, root) + ": " + notYet.What; got != stop {
					t.Fatalf("stop: got %q, want %q", got, stop)
				}
				return
			}
			if err != nil {
				t.Fatalf("Lower: %s", pinnedStop(err, root))
			}
			truth := onNode(t, absolute)
			if truth.exitCode != 0 || len(truth.stderr) != 0 {
				t.Fatalf("%s source Node: exit %d stderr %q", entry.Name(), truth.exitCode, truth.stderr)
			}
			sanitized, _ := natively(t, program)
			for _, backend := range []struct {
				name string
				got  run
			}{{"release", released(t, program)}, {"sanitized", sanitized}, {"JavaScript", onJavaScriptBackend(t, program)}} {
				if difference := disagreement(truth, backend.got); difference != "" {
					t.Fatalf("%s %s: %s: Node %q, %s %q", entry.Name(), backend.name, difference, truth.stdout, backend.name, backend.got.stdout)
				}
			}
		})
	}
	// A program lost from the directory must fail here, not shrink the walk.
	if programs != 3 {
		t.Fatalf("found %d programs, want 3", programs)
	}
}
