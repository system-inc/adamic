package oracle

import (
	"path/filepath"
	"testing"
)

// Like optional_intrinsic_test.go, compare both backends with the independent Node oracle.
func TestOptionalArraySpreadAgreesWithNode(test *testing.T) {
	test.Parallel()
	for _, name := range []string{
		"92-corpus.ts",
		"92-identity.ts",
		"92-mixed.ts",
		"92-nullish.ts",
		"92-optional-array-append.ts",
		"92-order.ts",
		"92-result.ts",
		"92-spread-count.ts",
		"92-unshift.ts",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "internal/oracle/testdata/optional_array_spread", name),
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
