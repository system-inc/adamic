package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

// A record spread from a source that may be undefined or null lowers where the record alone does,
// and the missing arm copies nothing, as JavaScript's { ...undefined } does (#bzrdem0, tracing.ts:183's
// { ...args, results }). Each program agrees with Node natively, sanitized and on JavaScript, in .ts
// and in .a: undefined_args (s1), overwritten_key (s2) and null_args. tracing_write_stack_event (s3,
// .ts, tsc's own shape) lowers past the spread and stops at a later wall, JSON.stringify of object
// references (#d9ep7de) at first, pinned below by its position and wall; main stops it at the spread instead. A
// fixed object that may be missing keeps main's stop, pinned in go/compiler/lower's
// TestRecordSpreadFromMissingFixedObjectStops (s4). Mutants: go/compiler/lower/record-spread-missing.mutants.md.
func TestRecordSpreadFromMissingAgreesWithNode(test *testing.T) {
	test.Parallel()
	directory := "go/tests/oracle/testdata/record_spread_missing"
	entries, readDirectoryError := os.ReadDir(filepath.Join(repository, directory))
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	programs := 0
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".a") && !strings.HasSuffix(entry.Name(), ".ts") {
			continue
		}
		programs++
		test.Run(entry.Name(), func(test *testing.T) {
			test.Parallel()
			if entry.Name() == "tracing_write_stack_event.ts" {
				recordSpreadFromMissingStopsAtJson(test, directory+"/"+entry.Name())
				return
			}
			loomViewsDAgrees(test, directory+"/"+entry.Name())
		})
	}
	if programs != 7 {
		test.Fatalf(
			"%d programs in %s, want 7: a program added or removed needs this count changed with it",
			programs,
			directory,
		)
	}
}

// recordSpreadFromMissingStopsAtJson pins tracing_write_stack_event.ts's stop. writeStackEvent, holding
// the spread, is declared before writeEvent and function bodies lower in declaration order, so a stop
// in writeEvent's JSON.stringify(args) at 28:37 is reached only after the spread on line 21 has lowered.
func recordSpreadFromMissingStopsAtJson(test *testing.T, relative string) {
	test.Helper()
	path, absolutePathError := filepath.Abs(filepath.Join(repository, relative))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	if node := onNode(test, path); node.exitCode != 0 {
		test.Fatalf("Node: %#v", node)
	}
	_, loweredError := lowered(test, path)
	// The stop's position and wall are what show the spread lowered. Its words are JSON.stringify's own,
	// which change as that wall's stops are reordered (main's moved from object references to recursive
	// array types at 28:37 while #bzrdem0 was in line), so only the position and the wall are pinned.
	const want = "tracing_write_stack_event.ts:42:43: stage 0 can't lower JSON.stringify "
	var notYet *lower.NotYet
	if !errors.As(loweredError, &notYet) || !strings.Contains(loweredError.Error(), want) {
		test.Errorf("got %v, want the spread lowered and JSON.stringify to stop at %s", loweredError, want)
	}
}
