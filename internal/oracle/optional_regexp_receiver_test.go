package oracle

import (
	"path/filepath"
	"testing"
)

// Like regexp_served_values_test.go, compare both backends with the independent Node oracle.
func TestOptionalRegExpReceiverAgreesWithNode(test *testing.T) {
	test.Parallel()
	for _, name := range []string{
		"121-condition.ts",
		"121-corpus.ts",
		"121-global.ts",
		"121-nested-argument.ts",
		"121-nullish.ts",
		"121-once.ts",
		"121-optional-regexp-test.ts",
		"121-parenthesized-receiver.ts",
		"121-result.ts",
		"121-ungrouped-cleared.ts",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "internal/oracle/testdata/optional_regexp_receiver", name),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			truth := onNode(test, path)
			if truth.exitCode != 0 {
				test.Fatalf("Node exit %d: %s", truth.exitCode, truth.stderr)
			}
			actual, leaked, comparable := nativelyCheckingLeaks(test, program, true)
			if leaked != "" {
				test.Errorf("leaks: %s", leaked)
			}
			if !comparable {
				test.Fatal("native observation unavailable")
			}
			for backend, got := range map[string]run{
				"native":     actual,
				"JavaScript": onJavaScriptBackend(test, program),
			} {
				if difference := disagreement(truth, got); difference != "" {
					test.Errorf(
						"%s: %s; Node stdout=%q; backend stdout=%q stderr=%q",
						backend,
						difference,
						truth.stdout,
						got.stdout,
						got.stderr,
					)
				}
			}
		})
	}
}
