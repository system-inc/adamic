package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

// callerPartPrograms is how many programs caller_part holds, each road twice, as .a and as .ts.
const callerPartPrograms = 238

// A caller's part, T[K] over a type parameter, is given only by the caller's own value (#sh592b6). tsc takes any
// value of the constraint into it, so a body could put 4660 where the caller reads a string, and native read
// address 4660 as one. Each program under caller_part is there as .a and as .ts. A lie_ program puts a number where
// the caller's string is promised, by one road each: in a function written for a generic slot, handed to one,
// returned, or stored; in the parts of what it returns; through a callback; by a class; and in a function or a
// class that declares T itself. An ok_ program is an honest one beside them, giving back the caller's own value.
// Each .stop file holds the stop whole, or "lowers", and a program that lowers is held to Node on release, sanitized
// native and JavaScript. go/compiler/lower/caller-part.mutants.md has the mutants.
// Ruling: Adamic.md#classes.generic-body-proof.
func TestCallerPartIsTheCallersOwn(test *testing.T) {
	test.Parallel()
	directory := "go/tests/oracle/testdata/caller_part"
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
			absolute, absolutePathError := filepath.Abs(filepath.Join(repository, directory, entry.Name()))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			expected, readError := os.ReadFile(absolute + ".stop")
			if readError != nil {
				test.Fatal(readError)
			}
			program, loweredError := lowered(test, absolute)
			if stop := strings.TrimSpace(string(expected)); stop != "lowers" || loweredError != nil {
				if got := callerPartStop(loweredError); got != stop {
					test.Fatalf("stop: got %q, want %q", got, stop)
				}
				return
			}
			truth := onNode(test, absolute)
			if truth.exitCode != 0 || len(truth.stderr) != 0 {
				test.Fatalf("source on Node: exit %d stderr %q", truth.exitCode, truth.stderr)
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
					test.Fatalf("%s: %s: Node %q, got %q", backend.name, difference, truth.stdout, backend.got.stdout)
				}
			}
		})
	}
	// A program lost from the directory must fail here, not shrink the walk.
	if programs != callerPartPrograms {
		test.Fatalf("found %d programs, want %d", programs, callerPartPrograms)
	}
}

// callerPartStop is a stop as caller_part's pins hold it: its wall, its line and column, and its words.
func callerPartStop(loweredError error) string {
	var refused *lower.Refused
	var notYet *lower.NotYet
	switch {
	case loweredError == nil:
		return "lowers"
	case errors.As(loweredError, &refused):
		return "Refused " + callerPartPlace(refused.Where) + " " + refused.What
	case errors.As(loweredError, &notYet):
		return "NotYet " + callerPartPlace(notYet.Where) + " " + notYet.What
	}
	return "Other " + loweredError.Error()
}

// callerPartPlace is a stop's line and column, without the path the checkout gives its file.
func callerPartPlace(where string) string {
	parts := strings.Split(where, ":")
	return strings.Join(parts[max(0, len(parts)-2):], ":")
}
