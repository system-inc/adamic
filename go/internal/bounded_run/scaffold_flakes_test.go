package bounded_run

import (
	"os"
	"path/filepath"
	"testing"
)

// TestScaffoldFlakes fails the first time it runs in one temporary directory and passes from then on.
func TestScaffoldFlakes(test *testing.T) {
	ran := filepath.Join(os.TempDir(), "scaffold-flaked")
	if _, statError := os.Stat(ran); statError == nil {
		return
	}
	if writeError := os.WriteFile(ran, nil, 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	test.Error("the planted flake fails its first run")
}
