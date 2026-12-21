package unit_key

import (
	"slices"
	"testing"
)

// A unit's key says what it holds: its closure's files in the tree, the files beside each package of it, its declared
// reads by content and by name, and the module graph's files, and nothing else the tree tracks. Mutants: holding left
// without the reads (shared/data.txt goes missing), or without the closure (lib/lib.go goes missing).
func TestAUnitKeyHoldsItsClosureItsReadsAndItsModuleFilesAndNoOtherPath(test *testing.T) {
	test.Parallel()
	keyer := wholeKeyOpen(test, wholeKeyRepository(test), Policy{
		CandidateExecutors: []byte("reads mid shared/data.txt\nreads mid README.md paths\n"),
	})
	result, keyError := keyer.Key(wholeKeyShared(), Unit{Package: wholeKeyModule + "/mid"})
	if keyError != nil {
		test.Fatal(keyError)
	}
	for _, held := range []string{
		"go.mod",
		"lib/lib.go",
		"lib/lib_test.go",
		"lib/testdata/data.txt",
		"lib/testdata/deep/data.txt",
		"mid/mid.go",
		"mid/mid_test.go",
		"mid/testdata/data.txt",
		"shared/data.txt",
	} {
		if !slices.Contains(result.Holds, held) {
			test.Errorf("Holds %q leaves out %s", result.Holds, held)
		}
	}
	for _, unheld := range []string{"README.md", "solo/solo.go", "top/top.go", "top/top_test.go", "other/other.go"} {
		if slices.Contains(result.Holds, unheld) {
			test.Errorf("Holds %q holds %s, which mid's key doesn't", result.Holds, unheld)
		}
	}
	if !slices.IsSorted(result.Holds) || len(slices.Compact(slices.Clone(result.Holds))) != len(result.Holds) {
		test.Errorf("Holds %q isn't sorted with each path once", result.Holds)
	}
	readsExpectList(test, "HoldsByName", result.HoldsByName, []string{"README.md"})
}
