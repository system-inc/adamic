package lint

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"regexp"
	"testing"
)

// Selecting one shard in a fresh process must look up its own shared inputs: both JSX oracles and the bundle that
// consumes them, each by its own key, with nothing carried over from another test. The child inherits this run's
// products (ADAMIC_BUILD_CACHE, ADAMIC_BUILD_CACHE_DIR), so on a runner it reads Workshop's and never builds; that each
// builds alone from an empty cache is what its TestProduct_ proves on Workshop.
func TestJsxLintTreesSetupIsolation(test *testing.T) {
	test.Parallel()
	executable, executableError := os.Executable()
	if executableError != nil {
		test.Fatal(executableError)
	}
	command := exec.CommandContext(
		context.Background(),
		executable,
		"-test.run=^TestJsxLintTrees_001$",
		"-test.v",
		"-test.skip=^TestProduct_",
	)
	command.Env = append(os.Environ(), "ADAMIC_TEST_SHARD=", "ADAMIC_JSX_SHARD_CHILD=")
	output, combinedOutputError := command.CombinedOutput()
	if combinedOutputError != nil {
		test.Fatalf("standalone shard failed: %v\n%s", combinedOutputError, output)
	}
	// The child looks up the tree setup itself. The parser and membership oracles are its build's inputs, so the
	// child looks them up only when the setup misses: a runner, and any warm cache, finds the setup and never needs
	// them (landable-11 and 12c's runs, Home, where this asked for all three and failed).
	products := []string{"jsx-tree-setup-v1"}
	if regexp.MustCompile(`(?m)build jsx-tree-setup-v1 [0-9a-f]{12} miss `).Match(output) {
		products = append(products, "jsx-parser", "jsx-membership")
	}
	for _, product := range products {
		if !productLookedUp(output, regexp.QuoteMeta(product)) {
			test.Fatalf("the child never looked up %s itself:\n%s", product, output)
		}
	}
	if !bytes.Contains(output, []byte("--- PASS: TestJsxLintTrees_001")) {
		test.Fatalf("the selected shard didn't pass:\n%s", output)
	}
}

// productLookedUp is whether output holds build_cache's census line for a product whose whole name matches name, a
// regular expression: the process found it (hit, fetched, audited) or built it (miss) itself.
func productLookedUp(output []byte, name string) bool {
	return regexp.MustCompile(`(?m)build (` + name + `) [0-9a-f]{12} (hit|miss|fetched|audited) `).Match(output)
}
