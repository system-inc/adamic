package scan_all

import (
	"os/exec"
	"testing"
)

// Compiler consumer: github.com/system-inc/adamic/compiler/lower.
func TestScanAllMainAnchorsMatchExactly(test *testing.T) {
	test.Parallel()
	out, combinedOutputError := exec.Command("python3", "make_overlay.py", "--check").CombinedOutput()
	if combinedOutputError != nil {
		test.Fatalf("%v: %s", combinedOutputError, out)
	}
}
