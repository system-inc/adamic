package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

// Inside a generic body a type parameter stays rigid (Adamic.md, the generic body, and the
// invariant-mutable entry, #p0fy047): a mutable slot holding T seen as one holding T's constraint, or
// anything wider, is a widening and refused, and a readonly one stays covariant. c01 to c03 are
// Correctness's: an append of an X into an X[] lowering, a T tsc infers wider than the array's element
// refused, and the Options hiding case with T nested in an array refused. s01 is scanner.ts:2934's
// decimalEscapes = append(decimalEscapes, { pos, end, value }) over core.ts's append overloads. b01 is
// put, whose `const wide: {}[] = to` wrote a 1 into a string[]; b02 and b03 are its Map and field forms,
// and b04 its readonly form, which lowers. r1 to r8 are Language's roads to the same widening inside
// f<T extends {}>(xs: T[]): an explicit type argument to an inner generic, a Set, a mutable tuple, a
// Record, a method seen bivariantly (r5 a method, r5b a property holding a function, each seen as a
// method taking {}, the one target tsc relates bivariantly), a generic class's field in a method, a
// nested closure, and T extends U seen as U. q01 to q03 are sys.ts:304's pollWatchedFileQueue<T extends
// WatchedFileWithIsClosed> handed a queue of a subtype, which reads T out of the queue and writes it
// back: q01 alone, q02 with sys.ts's host and its callbackOnWatchFileStat?.(...), which lowers since a
// function value called through ?. lowers (#036ve6w), and q03 with that call written as a checked one. Each program's
// stop is pinned in its .stop file as its wall, Refused or NotYet, where it stops, and the rule's tag when the stop
// names one, never another rule's words; or "lowers", and a lowering one is held to Node on release, sanitized
// native and JavaScript. go/compiler/lower/generic-body-rigid.mutants.md has the mutants.
// Ruling: Adamic.md#classes.generic-body-proof.
func TestGenericBodyKeepsTypeParameterRigid(test *testing.T) {
	test.Parallel()
	directory := "go/tests/oracle/testdata/generic_body_rigid"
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
			if stop := strings.TrimSpace(string(expected)); stop != "lowers" {
				if loweredError == nil {
					test.Fatalf("%s lowered, want %q", entry.Name(), stop)
				}
				if got := pinnedStop(loweredError, strings.TrimSuffix(absolute, path)); got != stop {
					test.Fatalf("stop: got %q, want %q", got, stop)
				}
				return
			}
			if loweredError != nil {
				test.Fatalf("Lower: %s", pinnedStop(loweredError, strings.TrimSuffix(absolute, path)))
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
	if programs != 40 {
		test.Fatalf("found %d programs, want 40", programs)
	}
}

// ruleTag is the tag a stop's fix ends with, (adamic/invariant-mutable), which names the rule.
var ruleTag = regexp.MustCompile(`\(([a-z]+(?:[/-][a-z]+)*)\)$`)

// pinnedStop is a stop as a pin holds it: its wall, where it stops with root taken off, and the rule's
// tag when it names one.
func pinnedStop(loweredError error, root string) string {
	var refused *lower.Refused
	var notYet *lower.NotYet
	switch {
	case errors.As(loweredError, &refused):
		stop := "Refused " + strings.TrimPrefix(refused.Where, root)
		if tag := ruleTag.FindStringSubmatch(refused.Fix); tag != nil {
			stop += " " + tag[1]
		}
		return stop
	case errors.As(loweredError, &notYet):
		return "NotYet " + strings.TrimPrefix(notYet.Where, root)
	}
	return "Other " + strings.ReplaceAll(loweredError.Error(), root, "")
}
