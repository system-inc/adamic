package gate

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// A checkout of one of the change's commits comes up whole from a change whose repository is a bare history the job
// can't write, as Loom's runner lays one root's, and nothing under that history moves: no worktree of it recorded, no
// file added or changed. Removed, the checkout is gone. Mutant: the checkout added as a worktree of the change's
// repository again (git can't write its record into the history, and the checkout doesn't come up).
func TestAddWorktreeWritesNothingIntoTheChangesRepository(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(map[string]string{"README.md": "base\n"})
	candidate := made.Commit(map[string]string{"README.md": "candidate\n"})
	history := filepath.Join(test.TempDir(), "adamic.git")
	made.Git("clone", "--quiet", "--bare", made.Root, history)
	before := listingOf(test, history)
	setDirectoryModes(test, history, 0o555)
	test.Cleanup(func() { setDirectoryModes(test, history, 0o755) })
	change := Change{Base: base, Candidate: candidate, Repository: history}
	directory := filepath.Join(test.TempDir(), "candidate")
	worktree, addError := AddWorktree(change, candidate, directory, nil)
	if addError != nil {
		test.Fatalf("no checkout of the candidate came up from a history the job can't write: %v", addError)
	}
	if read, readError := os.ReadFile(filepath.Join(directory, "README.md")); readError != nil ||
		string(read) != "candidate\n" {
		test.Errorf("the checkout's README.md reads %q (%v), want the candidate's", read, readError)
	}
	if after := listingOf(test, history); !slices.Equal(after, before) {
		test.Errorf("the history moved under the checkout:\n%q\nwant\n%q", after, before)
	}
	if removeError := worktree.Remove(); removeError != nil {
		test.Fatal(removeError)
	}
	if _, statError := os.Lstat(directory); !os.IsNotExist(statError) {
		test.Errorf("the checkout is still at %s after its removal (%v)", directory, statError)
	}
}

// listingOf is every entry under root, by its path from root, with its mode and, for a file, its size, sorted.
func listingOf(test *testing.T, root string) []string {
	test.Helper()
	var listing []string
	walkError := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkError error) error {
		if walkError != nil {
			return walkError
		}
		information, informationError := entry.Info()
		if informationError != nil {
			return informationError
		}
		relative, relativeError := filepath.Rel(root, path)
		if relativeError != nil {
			return relativeError
		}
		size := int64(0)
		if information.Mode().IsRegular() {
			size = information.Size()
		}
		listing = append(listing, fmt.Sprintf("%s %s %d", relative, information.Mode().Type(), size))
		return nil
	})
	if walkError != nil {
		test.Fatal(walkError)
	}
	slices.Sort(listing)
	return listing
}

// setDirectoryModes gives every directory under root, root's own among them, mode, so 0o555 keeps the job's account
// from writing anything under it, as a history laid root's does, and 0o755 gives it back for the test's cleanup.
func setDirectoryModes(test *testing.T, root string, mode fs.FileMode) {
	test.Helper()
	walkError := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkError error) error {
		if walkError != nil {
			return walkError
		}
		if entry.IsDir() {
			return os.Chmod(path, mode)
		}
		return nil
	})
	if walkError != nil {
		test.Fatal(walkError)
	}
}
