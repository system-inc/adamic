package main

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/compiler/load"
	"github.com/system-inc/adamic/compiler/lower"
	"github.com/system-inc/adamic/compiler/native"
	"github.com/system-inc/adamic/testing/child_guard"
	"github.com/system-inc/adamic/testing/test_deadline"
)

func TestRuntimeFeaturesMatchNode(test *testing.T) {
	test.Parallel()
	fixture := "../../../internal/oracle/testdata/closure_convention_nested.a"
	program, loadError := load.Load([]string{fixture})
	if loadError != nil {
		test.Fatal(loadError)
	}
	lowered, lowerError := lower.Lower(context.Background(), program)
	if lowerError != nil {
		test.Fatal(lowerError)
	}
	if !strings.Contains(native.C(lowered), "#define ADAMIC_CLOSURE_CONVENTION 1\n") {
		test.Fatal("fixture does not enable closure convention")
	}
	binary := filepath.Join(test.TempDir(), "program")
	runError := run([]string{"decode-ascii", "../../../compiler/native_runtime/c", fixture, "native", binary})
	if runError != nil {
		test.Fatal(runError)
	}
	actual, actualStderr, captureError := child_guard.Capture(
		test_deadline.Context(test),
		exec.CommandContext(test.Context(), binary),
	)
	if captureError != nil {
		test.Fatalf("native: %v: %s%s", captureError, actual, actualStderr)
	}
	expected, expectedStderr, captureError := child_guard.Capture(
		test_deadline.Context(test),
		exec.CommandContext(
			test.Context(),
			"node",
			"--disable-warning=ExperimentalWarning",
			"../../../oracle/node.mjs",
			fixture,
		),
	)
	if captureError != nil {
		test.Fatalf("Node: %v: %s%s", captureError, expected, expectedStderr)
	}
	if string(actual) != string(expected) || string(actualStderr) != string(expectedStderr) {
		test.Fatalf("native %q %q != Node %q %q", actual, actualStderr, expected, expectedStderr)
	}
	test.Logf("Node/native output: %q", actual)
}
