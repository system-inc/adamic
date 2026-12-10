package cloud

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/compiler/toolchain"
)

// fast-gate's product_order_test.py, run here so a gate runs it, as meter-daily's outcome_test.py is (#rqse3a8). It
// holds that every product-order generator refuses an argument it doesn't know with exit 2 and leaves
// product-order.json byte for byte, so a mistyped --check can't rewrite the order and pass. It needs nothing but
// python3: each generator runs from a copy in a temporary tree of its own, no network.
func TestFastGateProductOrderArguments(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "fast-gate-product-order.txt")
	output, createError := os.Create(path)
	if createError != nil {
		test.Fatal(createError)
	}
	// -B writes no bytecode, and -X pycache_prefix reads it only under an empty directory of the test's own, never a
	// __pycache__ in the tree, which no key holds; -s leaves the user site, and a usercustomize there, off sys.path.
	command := toolchain.Command(
		"python3",
		"-B",
		"-s",
		"-X",
		"pycache_prefix="+test.TempDir(),
		"-m",
		"unittest",
		"-v",
		"product_order_test",
	)
	command.Dir = "fast-gate"
	command.Stdout = output
	command.Stderr = output
	runError := command.Run()
	if closeError := output.Close(); closeError != nil {
		test.Fatal(closeError)
	}
	data, readError := os.ReadFile(path)
	if readError != nil {
		test.Fatal(readError)
	}
	if runError != nil {
		test.Fatalf("fast-gate product-order tests: %v\n%s", runError, data)
	}
	test.Logf("fast-gate product-order tests passed:\n%s", data)
}
