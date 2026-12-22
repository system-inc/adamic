package build_cache

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A product that holds another is keyed anew by an edit to a file the other declares, by another version of a tool it
// names and by another of its flags, and keeps its key when nothing of the other moves. The inputs it was given are as
// they were. Mutant: the other's key left out of the flag, and every change keeps the key.
func TestAProductHoldingAnotherMovesWithIt(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	write := func(content string) {
		test.Helper()
		if writeError := os.WriteFile(filepath.Join(root, "other.txt"), []byte(content), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	given := Inputs{Name: "reader", Flags: slices.Grow([]string{"-O2"}, 4)}
	key := func(other Inputs) string {
		test.Helper()
		inputs, holdingError := HoldingProducts(root, given, other)
		if holdingError != nil {
			test.Fatal(holdingError)
		}
		held, keyError := Key(root, inputs)
		if keyError != nil {
			test.Fatal(keyError)
		}
		return held
	}
	other := Inputs{Name: "other", Files: []string{"other.txt"}, Flags: []string{"-g"}, Toolchain: []string{"clang 20"}}
	write("one")
	before := key(other)
	if again := key(other); again != before {
		test.Error("the key moved with nothing of the other product changed")
	}
	flagged, retooled := other, other
	flagged.Flags = []string{"-g", "-O1"}
	retooled.Toolchain = []string{"clang 21"}
	for name, changed := range map[string]Inputs{"flags": flagged, "tools": retooled} {
		if key(changed) == before {
			test.Errorf("a change to the other product's %s kept the key", name)
		}
	}
	write("two")
	if key(other) == before {
		test.Error("an edit to a file the other product declares kept the key")
	}
	if !slices.Equal(given.Flags, []string{"-O2"}) {
		test.Errorf("the given inputs' flags are now %q", given.Flags)
	}
	gone := Inputs{Name: "gone", Files: []string{"gone.txt"}}
	if _, holdingError := HoldingProducts(root, given, gone); holdingError == nil {
		test.Error("a product whose file isn't there was held without an error")
	}
}
