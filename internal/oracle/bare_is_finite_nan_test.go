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
// lowered. value_read.ts reads isNaN as a value, not a call, and keeps the stop it had before. Each program's .stop
// says "lowers", or its stop's kind, place and words. bare_is_finite_nan.mutants.md has the mutant.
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
			expected, err := os.ReadFile(absolute + ".stop")
			if err != nil {
				t.Fatal(err)
			}
			program, err := lowered(t, absolute)
			if stop := strings.TrimSpace(string(expected)); stop != "lowers" {
				root := strings.TrimSuffix(absolute, path)
				var notYet *lower.NotYet
				var refused *lower.Refused
				got := ""
				switch {
				case errors.As(err, &notYet):
					got = "NotYet " + strings.TrimPrefix(notYet.Where, root) + ": " + notYet.What
				case errors.As(err, &refused):
					got = "Refused " + strings.TrimPrefix(refused.Where, root) + ": " + refused.What
				default:
					t.Fatalf("%s: got %v, want %q", entry.Name(), err, stop)
				}
				if got != stop {
					t.Fatalf("stop: got %q, want %q", got, stop)
				}
				return
			}
			if err != nil {
				t.Fatalf("Lower: %s", pinnedStop(err, strings.TrimSuffix(absolute, path)))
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
