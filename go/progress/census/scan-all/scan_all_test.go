package scan_all

import (
	"os/exec"
	"testing"
)

// Compiler consumer: github.com/system-inc/adamic/go/compiler/lower.
func TestScanAllMainAnchorsMatchExactly(test *testing.T) {
	test.Parallel()
	// python3 lists this folder and the latent census's for each module make_overlay.py imports, and a file in either
	// can stand in for one of the standard library.
	// Reads paths: go/progress/census/scan-all/*
	// Reads paths: go/progress/census/latent/*
	// Reads: go/progress/census/latent/*.py
	out, combinedOutputError := exec.Command("python3", "make_overlay.py", "--check").CombinedOutput()
	if combinedOutputError != nil {
		test.Fatalf("%v: %s", combinedOutputError, out)
	}
}
