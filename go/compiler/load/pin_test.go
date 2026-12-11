package load

import (
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/internal/submodules"
	"github.com/system-inc/adamic/go/tests/helpers/tracked"
)

// typeScriptCommit is the typescript-go stage 0 was last verified against: the TypeScript submodule
// inside the cohere submodule.
//
// The shims reach the compiler's internals, which upstream can reshape on any commit, so a bump is a
// gate, not a chore: when cohere moves its TypeScript, this test fails, the suite runs against the
// new checker, and the commit that updates this constant is the record that it passed.
const typeScriptCommit = "4c947079567871c49398ee901979f411e59f1ab6"

func TestTypeScriptIsThePinnedCommit(test *testing.T) {
	test.Parallel()
	// The path is read from the .gitmodules files by the submodule's name, never spelled here, since cohere moves
	// TypeScript to libraries/typescript_go and keeps its name. A refusal stops the test in the reader's words: a
	// guessed path would answer for a checkout that isn't the one cohere declares. submodules.Path opens the root
	// .gitmodules and, by name, each one under the cohere checkout.
	// Reads: .gitmodules
	// Reads: libraries/cohere
	path, pathError := submodules.Path("../../..", "TypeScript")
	if pathError != nil {
		test.Fatal(pathError)
	}
	// git where the submodule has .git, else the tree's manifest, as a Loom runner's unpacked source has.
	got, headError := tracked.Head(filepath.Join("../../..", filepath.FromSlash(path)))
	if headError != nil {
		test.Fatalf(
			"reading the TypeScript submodule's commit: %v (run git submodule update --init --recursive)",
			headError,
		)
	}
	if got != typeScriptCommit {
		test.Errorf(
			"TypeScript is at %s, and stage 0 was verified against %s. Run the suite against it, then update typeScriptCommit",
			got,
			typeScriptCommit,
		)
	}
}
