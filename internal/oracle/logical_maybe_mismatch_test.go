package oracle

import (
	"path/filepath"
	"strings"
	"testing"
)

// A logical whose right operand is held as one maybe pair and whose result is held as another
// (#thwgcax). isReady(holder) && holder.value over a number | undefined field the checker narrowed
// to undefined is false | undefined, a boolean | undefined result, and fit leaves the field's number
// pair as it is, so lowering emitted C assigning the one to the other, which clang refused on a
// valid program. narrowed_number.ts now stops at the && with both representations named, and Node
// is held to its output so the program is known to run. Mutant (scratch-thw/proof.sh): the check
// removed, and narrowed_number.ts lowers and goes red at clang again.
func TestLogicalMaybeMismatchStops(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "internal/oracle/testdata/logical_maybe_mismatch/narrowed_number.ts"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	truth := onNode(test, path)
	if truth.exitCode != 0 || string(truth.stdout) != "absent\n" {
		test.Fatalf(
			"Node: exit %d, stdout %q, want %q, stderr %q",
			truth.exitCode,
			truth.stdout,
			"absent\n",
			truth.stderr,
		)
	}
	program, loweredError := lowered(test, path)
	want := "narrowed_number.ts:14:8: stage 0 can't lower a logical operand held as number | undefined where its result is held as boolean | undefined yet"
	if loweredError == nil {
		// Built anyway, so a lost stop says what native makes of the program, clang's refusal at main.
		got := releasedUncached(test, program)
		test.Fatalf(
			"lowered, want a stop ending %q; native: exit %d, stdout %q, stderr %q",
			want,
			got.exitCode,
			got.stdout,
			got.stderr,
		)
	}
	if !strings.HasSuffix(loweredError.Error(), want) {
		test.Fatalf("got %v, want a stop ending %q", loweredError, want)
	}
}

// The two neighbors the stop must not reach, each lowered and held to Node natively, sanitized and
// on JavaScript, and leaking nothing: unnarrowed_number.ts, whose && is a union the right is boxed
// into (absent, then present), and narrowed_boolean.ts, whose boolean | undefined field is already
// held as its false | undefined result (absent).
func TestLogicalMaybeMismatchAgreesWithNode(test *testing.T) {
	test.Parallel()
	for _, path := range []string{
		"internal/oracle/testdata/logical_maybe_mismatch/unnarrowed_number.ts",
		"internal/oracle/testdata/logical_maybe_mismatch/narrowed_boolean.ts",
	} {
		test.Run(filepath.Base(path), func(test *testing.T) {
			test.Parallel()
			loomViewsDAgrees(test, path)
			program, loweredError := lowered(test, repository+"/"+path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			_, binary := natively(test, program)
			if report := leaks(test, program, binary); report != "" {
				test.Fatalf("leaked: %s", report)
			}
		})
	}
}
