package plan

import (
	"slices"
	"testing"
)

// A guard-only line is held to the comments as a reads line is: one written by hand, which the comments' classes don't
// make, is a red on its line. Mutant: guard-only lines left out of the drift, and the hand-written mark goes unnamed.
func TestReadsNamesAGuardOnlyLineTheCommentsDontMake(test *testing.T) {
	test.Parallel()
	made, _ := readsFixture(test)
	candidate := made.commit(map[string]string{
		"go/command/steward/policy/executors.txt": "reads reader data/*.txt\nguard-only reader data/*.txt\n",
	})
	found, checkError := checkReads(made.judged(candidate, candidate))
	if checkError != nil {
		test.Fatal(checkError)
	}
	const want = "go/command/steward/policy/executors.txt:2 ReadsLineUndeclared"
	if got := places(found.reds); !slices.Contains(got, want) {
		test.Errorf("reads found %v, want %s, the hand-written guard-only line", got, want)
	}
}
