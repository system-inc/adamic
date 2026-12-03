package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native"
)

// Not parallel: main reads process-wide os.Args.
func TestRuntimeFeaturesMatchNode(test *testing.T) {
	fixture := "../../../internal/oracle/testdata/closure_convention_nested.a"
	program, err := load.Load([]string{fixture})
	if err != nil {
		test.Fatal(err)
	}
	lowered, err := lower.Lower(context.Background(), program)
	if err != nil {
		test.Fatal(err)
	}
	if !strings.Contains(native.C(lowered), "#define ADAMIC_CLOSURE_CONVENTION 1\n") {
		test.Fatal("fixture does not enable closure convention")
	}
	binary := filepath.Join(test.TempDir(), "program")
	previous := os.Args
	defer func() { os.Args = previous }()
	os.Args = []string{"decode-ascii", "../../../internal/native_runtime/c", fixture, "native", binary}
	main()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	actual, err := exec.CommandContext(ctx, binary).CombinedOutput()
	if err != nil {
		test.Fatalf("native: %v: %s", err, actual)
	}
	expected, err := exec.CommandContext(
		ctx,
		"node",
		"--disable-warning=ExperimentalWarning",
		"../../../oracle/node.mjs",
		fixture,
	).CombinedOutput()
	if err != nil {
		test.Fatalf("Node: %v: %s", err, expected)
	}
	if string(actual) != string(expected) {
		test.Fatalf("native %q != Node %q", actual, expected)
	}
	test.Logf("Node/native output: %q", actual)
}
