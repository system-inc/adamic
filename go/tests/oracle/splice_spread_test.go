package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

// TestSpliceSpread holds splice with a spread among its items (#p1qw4kf), which tsc's own
// insertStatementsAfterPrologue writes as to.splice(statementIndex, 0, ...from). The items are packed as
// push packs them, every spread expanded before the array changes, and array_splice_arguments resolves
// the insertion index before it removes. Each .ts program but the stop is held to Node on the release
// build, the sanitized build under the leak check and the JavaScript backend, and must lower through
// array_splice_arguments: the site's shape, called with objects; a negative start, a start and a count
// past the end; an empty spread beside the old roads; the array spread into itself; plain items mixed
// with several spreads of numbers, strings and objects, in JavaScript's order; and an item that throws
// after a spread, which leaves the array as it was and releases what was packed. stop_representation.ts
// spreads functions into objects that have a name and stops where each is seen as one (#ppkjh2p). The mutants are in
// testdata/splice_spread/mutants.md.
func TestSpliceSpread(test *testing.T) {
	test.Parallel()
	directory := "go/tests/oracle/testdata/splice_spread"
	entries, readDirectoryError := os.ReadDir(filepath.Join(repository, directory))
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	programs := 0
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) != ".ts" {
			continue
		}
		programs++
		test.Run(entry.Name(), func(test *testing.T) {
			test.Parallel()
			absolute, absolutePathError := filepath.Abs(filepath.Join(repository, directory, entry.Name()))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := onNode(test, absolute)
			if truth.exitCode != 0 || len(truth.stderr) != 0 {
				test.Fatalf("source Node: exit %d stderr %q", truth.exitCode, truth.stderr)
			}
			program, loweredError := lowered(test, absolute)
			if entry.Name() == "stop_representation.ts" {
				var notYet *lower.NotYet
				if !errors.As(loweredError, &notYet) || !strings.Contains(
					loweredError.Error(),
					"a function value of type () => number seen as { readonly name: string; }, an object type without a call signature",
				) {
					test.Fatalf("want each function stopped where it's seen as an object, got %v", loweredError)
				}
				return
			}
			if loweredError != nil {
				test.Fatalf("Lower: %v", loweredError)
			}
			spliced := false
			for _, function := range program.Functions {
				spliced = spliced || function.Name == "array_splice_arguments"
			}
			if !spliced {
				test.Fatal("no splice lowered through array_splice_arguments")
			}
			sanitized, leaked, comparable := nativelyCheckingLeaks(test, program, true)
			if leaked != "" {
				test.Errorf("leaks: %s", leaked)
			}
			backends := []struct {
				name string
				got  run
			}{{"release", released(test, program)}, {"JavaScript", onJavaScriptBackend(test, program)}}
			if comparable {
				backends = append(backends, struct {
					name string
					got  run
				}{"sanitized", sanitized})
			}
			for _, backend := range backends {
				if difference := disagreement(truth, backend.got); difference != "" {
					test.Errorf(
						"%s: %s: Node %q, %s %q, stderr %q",
						backend.name,
						difference,
						truth.stdout,
						backend.name,
						backend.got.stdout,
						backend.got.stderr,
					)
				}
			}
		})
	}
	// A program lost from the directory must fail here, not shrink the walk.
	if programs != 7 {
		test.Fatalf("found %d programs, want 7", programs)
	}
}
