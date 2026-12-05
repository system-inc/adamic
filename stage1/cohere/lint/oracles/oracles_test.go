package oracles

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An overlay that won't leave the product directory fails, naming the overlay, while one that goes leaves nothing:
// left there, it would be cached as product bytes holding this checkout's paths. removeOverlay is the removal each
// overlay build here defers and joins to its build's error (jsxGoOracle, completeSuggestionBuildOracle,
// suggestionAlongsideGoOracle and rulesAgreeCaptureUpstream), so the test plants a non-empty directory at an overlay's
// path, which neither unlink nor rmdir removes under any user, root included, and asks removeOverlay to remove it. The
// mutant it catches is removeOverlay reverted to ignore the removal's error, as the builds' `defer os.Remove(path)`
// did, which returns nil with the directory still in the product.
func TestRemoveOverlayFailsWhenTheOverlayCantBeRemoved(test *testing.T) {
	test.Parallel()
	directory := test.TempDir()
	removed := filepath.Join(directory, "removed.json")
	if writeError := os.WriteFile(removed, []byte("{}"), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	if removeError := removeOverlay(removed); removeError != nil {
		test.Fatalf("an overlay that went still failed: %v", removeError)
	}
	if _, statError := os.Stat(removed); !errors.Is(statError, os.ErrNotExist) {
		test.Fatalf("the overlay %s stayed: %v", removed, statError)
	}
	kept := filepath.Join(directory, "kept.json")
	if mkdirError := os.Mkdir(kept, 0o755); mkdirError != nil {
		test.Fatal(mkdirError)
	}
	if writeError := os.WriteFile(filepath.Join(kept, "entry"), nil, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	removeError := removeOverlay(kept)
	if removeError == nil {
		test.Fatalf("removing %s passed with it still in the product directory", kept)
	}
	if !strings.Contains(removeError.Error(), kept) {
		test.Fatalf("removing the overlay failed without naming %s: %v", kept, removeError)
	}
}
