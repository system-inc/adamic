// Package product_orders holds the guards that keep product-order.json true to the product tests of
// go/compiler/native's fs.watch and readiness-source harnesses. They read the order and the scripts that write it, so
// they're a package of their own: go/compiler/native's key would hold all of go/command/steward/policy's scripts, and
// its tests would run for an edit to any.
package product_orders

import (
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// The tree builds each fs.watch harness product ahead by its row in go/command/steward/policy/product-order.json,
// which fswatch-product-order.py writes from the names of the product tests. A product added without rerunning it reds
// this test. Mutant: a product's row left out of the order.
func TestFileSystemWatchHarnessProductOrderIsCurrent(test *testing.T) {
	test.Parallel()
	// python3 runs the generator, which holds the order to what it would write from the product tests' names.
	// python3 looks for each module it imports in the script's own folder first, so it lists that folder, and a file
	// there can stand in for a module of the standard library.
	// Reads paths: go/command/steward/policy/*
	// Reads: go/command/steward/policy/*.py
	// Reads: go/command/steward/policy/product-order.json
	// The generator reads the two files whose product tests it names, and how many groups the runtime archives come in.
	// Reads: go/compiler/native/fswatch_test.go
	// Reads: go/tests/oracle/library_node_watch_test.go
	// Reads: go/compiler/native/runtime_products/runtimeproducts.go
	script, absolutePathError := filepath.Abs("../../command/steward/policy/fswatch-product-order.py")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	stdout, stderr, captureError := child_guard.Capture(
		test_deadline.Context(test),
		exec.CommandContext(test.Context(), "python3", script, "--check"),
	)
	if captureError != nil {
		test.Fatalf("fs.watch product generator: %v\n%s%s", captureError, stdout, stderr)
	}
}

// The tree builds each readiness-source product ahead by its row in go/command/steward/policy/product-order.json,
// which sources-product-order.py writes from the TestProduct_ names of go/compiler/native's sources_test.go. A product
// added there without rerunning it reds this test. Mutant: a product's row left out of the order.
func TestSourceProductOrderIsCurrent(test *testing.T) {
	test.Parallel()
	// python3 runs the generator, which holds the order to what it would write from the product tests' names.
	// python3 looks for each module it imports in the script's own folder first, so it lists that folder, and a file
	// there can stand in for a module of the standard library.
	// Reads paths: go/command/steward/policy/*
	// Reads: go/command/steward/policy/*.py
	// Reads: go/command/steward/policy/product-order.json
	// The generator reads the file whose product tests it names.
	// Reads: go/compiler/native/sources_test.go
	script, absolutePathError := filepath.Abs("../../command/steward/policy/sources-product-order.py")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	stdout, stderr, captureError := child_guard.Capture(
		test_deadline.Context(test),
		exec.CommandContext(test.Context(), "python3", script, "--check"),
	)
	if captureError != nil {
		test.Fatalf("readiness-source product generator: %v\n%s%s", captureError, stdout, stderr)
	}
}
