package scanall

import (
	"os/exec"
	"testing"
)

// Compiler consumer: github.com/system-inc/adamic/internal/lower.
func TestScanAllMainAnchorsMatchExactly(test *testing.T) {
	test.Parallel()
	out, err := exec.Command("python3", "make_overlay.py", "--check").CombinedOutput()
	if err != nil {
		test.Fatalf("%v: %s", err, out)
	}
}
