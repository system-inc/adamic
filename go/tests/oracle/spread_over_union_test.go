package oracle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native"
)

// spreadOverUnionPrograms is how many programs spread_over_union holds, each twice, as .a and as .ts.
const spreadOverUnionPrograms = 40

// A spread that writes over a field whose type holds more than one kind can't trust that type for the slot the source
// brings (#xwhphp3): an object with v: 4660 seen as v: string | number holds a bare number there, and the copy's write
// released 4660 as an address. Each program under spread_over_union is there as .a and as .ts, and writes such a
// field: over a number or a boolean held bare, a string, a real box, or undefined where the type says a number or a
// boolean may be; by a method; two at once; in a loop over its own result; from a source used again after, made for
// the spread, or a class's instance; and with a value that runs code. Each agrees with Node released, sanitized with
// the leak check, on the counted build with its counts balanced, and on the JavaScript backend, and its C calls
// adamic_object_spread_with, which lays the result out from the source's own slots.
// go/compiler/lower/spread-over-union.mutants.md has the mutant.
func TestSpreadOverUnionAgrees(test *testing.T) {
	test.Parallel()
	directory := "go/tests/oracle/testdata/spread_over_union"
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
			path, absolutePathError := filepath.Abs(filepath.Join(repository, directory, entry.Name()))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := onNode(test, path)
			if truth.exitCode != 0 || len(truth.stdout) == 0 || len(truth.stderr) != 0 {
				test.Fatalf("source on Node: exit %d stdout %q stderr %q", truth.exitCode, truth.stdout, truth.stderr)
			}
			source, readError := os.ReadFile(path)
			if readError != nil {
				test.Fatal(readError)
			}
			graphSharedAllocationBalanced(test, strings.TrimPrefix(filepath.Ext(path), "."), string(source), false)
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatalf("Lower: %v", loweredError)
			}
			if !strings.Contains(native.C(program), "adamic_object_spread_with(") {
				test.Error("the C never calls adamic_object_spread_with")
			}
			sanitized, leaked, comparable := nativelyCheckingLeaks(test, program, true)
			if leaked != "" {
				test.Errorf("leaks: %s", leaked)
			}
			if !comparable {
				sanitized = truth
			}
			for _, backend := range []struct {
				name string
				got  run
			}{
				{"release", released(test, program)},
				{"sanitized", sanitized},
				{"JavaScript", onJavaScriptBackend(test, program)},
			} {
				if difference := disagreement(truth, backend.got); difference != "" {
					test.Errorf(
						"%s: %s: Node %q, got exit %d stdout %q stderr %q",
						backend.name,
						difference,
						truth.stdout,
						backend.got.exitCode,
						backend.got.stdout,
						backend.got.stderr,
					)
				}
			}
		})
	}
	// A program lost from the directory must fail here, not shrink the walk.
	if programs != spreadOverUnionPrograms {
		test.Fatalf("found %d programs, want %d", programs, spreadOverUnionPrograms)
	}
}
