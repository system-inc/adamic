package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

// stopPrograms runs every program of a testdata directory against the .stop file beside it, which holds the stop
// whole, or "lowers". A program that lowers is held to Node on release, sanitized native and JavaScript. want is how
// many programs the directory holds.
func stopPrograms(test *testing.T, directory string, want int) {
	test.Helper()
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
				if got := programStop(loweredError); got != stop {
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
	if programs != want {
		test.Fatalf("found %d programs, want %d", programs, want)
	}
}

// programStop is a stop as its .stop file holds it: its wall, its line and column, and its words.
func programStop(loweredError error) string {
	var refused *lower.Refused
	var notYet *lower.NotYet
	switch {
	case loweredError == nil:
		return "lowers"
	case errors.As(loweredError, &refused):
		return "Refused " + programPlace(refused.Where) + " " + refused.What
	case errors.As(loweredError, &notYet):
		return "NotYet " + programPlace(notYet.Where) + " " + notYet.What
	}
	return "Other " + loweredError.Error()
}

// programPlace is a stop's line and column, without the path the checkout gives its file.
func programPlace(where string) string {
	parts := strings.Split(where, ":")
	return strings.Join(parts[max(0, len(parts)-2):], ":")
}
