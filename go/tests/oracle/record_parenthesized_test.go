package oracle

import (
	"path/filepath"
	"strings"
	"testing"
)

// A parenthesized record read is judged at the access inside its parentheses, never cast as one
// itself: recordLiteralRead's walk once turned (r["k"]) into a lowering panic (#grc95d6).
// Ruling: Adamic.md#narrowing.narrowed-record-optional-operand.
func TestRecordParenthesizedReads(test *testing.T) {
	test.Parallel()
	for _, name := range []string{"p2_optional_length", "p4_property"} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/record_parenthesized/"+name+".ts"),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			truth := onNode(test, path)
			backend := onJavaScriptBackend(test, program)
			if diff := disagreement(truth, backend); diff != "" {
				test.Fatalf(
					"javascript: %s; Node stdout %q exit %d; backend stdout %q exit %d",
					diff,
					truth.stdout,
					truth.exitCode,
					backend.stdout,
					backend.exitCode,
				)
			}
			actual, leaked, comparable := nativelyCheckingLeaks(test, program, true)
			if leaked != "" {
				test.Fatalf("leaks: %s", leaked)
			}
			if comparable {
				if diff := disagreement(truth, actual); diff != "" {
					test.Fatalf("native: %s", diff)
				}
			}
		})
	}
	// String() of the array the read gives isn't lowered yet (ToPrimitive), so it stops at the read's
	// position, 3:20, as an answer, never a panic.
	test.Run("p1_value", func(test *testing.T) {
		test.Parallel()
		path, absolutePathError := filepath.Abs(
			filepath.Join(repository, "go/tests/oracle/testdata/record_parenthesized/p1_value.ts"),
		)
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		_, loweredError := lowered(test, path)
		if loweredError == nil || !strings.Contains(loweredError.Error(), "p1_value.ts:3:20: stage 0 can't lower") {
			test.Fatalf("want a NotYet at 3:20, got %v", loweredError)
		}
	})
	// p3's key is written first, which narrows the read present, so #70kdt66's stop takes the ?. under it
	// (fail-closed until #kxhybke): the access inside the parentheses reaches it, never the panic.
	test.Run("p3_written_template", func(test *testing.T) {
		test.Parallel()
		path, absolutePathError := filepath.Abs(
			filepath.Join(repository, "go/tests/oracle/testdata/record_parenthesized/p3_written_template.ts"),
		)
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		_, loweredError := lowered(test, path)
		if loweredError == nil ||
			!strings.Contains(loweredError.Error(), "a record's value narrowed present and read under ?.") {
			test.Fatalf("want #70kdt66's NotYet, got %v", loweredError)
		}
	})
	test.Run("p5_prototype_name", func(test *testing.T) {
		test.Parallel()
		path, absolutePathError := filepath.Abs(
			filepath.Join(repository, "go/tests/oracle/testdata/record_parenthesized/p5_prototype_name.ts"),
		)
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		_, loweredError := lowered(test, path)
		if loweredError == nil || !strings.Contains(loweredError.Error(), "names an Object.prototype member") {
			test.Fatalf("want the prototype-name refusal at the access inside the parentheses, got %v", loweredError)
		}
	})
}
