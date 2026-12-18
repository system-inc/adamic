package unit_key

import (
	"strings"
	"testing"
)

// A tracked file's File is its bytes and true, by its path from the root, a path below a directory included. Mutant:
// File returns no bytes for a tracked file, or reads another path than the one it is given.
func TestATreesFileIsTheBytesOfATrackedFile(test *testing.T) {
	test.Parallel()
	tree := openTestTree(test, newTreeTestRepository(test))
	for _, row := range []struct {
		name string
		want string
	}{
		{"a.txt", "alpha\n"},
		{"dir/b.txt", "beta\n"},
		{"run.sh", "#!/bin/sh\n"},
	} {
		content, found, fileError := tree.File(row.name)
		if fileError != nil {
			test.Fatalf("File(%q): %v", row.name, fileError)
		}
		if !found || string(content) != row.want {
			test.Errorf("File(%q) is (%q, %v), want (%q, true)", row.name, content, found, row.want)
		}
	}
}

// A path the tree holds no file at is not there and no error, which is how module_graph learns a go.mod or a go.sum is
// absent, whether the path's directory is there or not. Mutant: File returns the read error for a path that isn't
// there.
func TestATreesFileOfAPathItDoesNotHoldIsNotThereAndNoError(test *testing.T) {
	test.Parallel()
	tree := openTestTree(test, newTreeTestRepository(test))
	for _, name := range []string{"nothing-here.txt", "dir/nothing-here.txt", "no/such/directory/file.txt"} {
		content, found, fileError := tree.File(name)
		if content != nil || found || fileError != nil {
			test.Errorf("File(%q) is (%q, %v, %v), want (nil, false, nil)", name, content, found, fileError)
		}
	}
}

// A file the checkout holds that the index doesn't track is an error naming it, never its bytes: go reads it and the
// commit doesn't hold it, so no entry made from the index can stand for it. Mutant: File's tracked check is dropped,
// so the untracked file's bytes are given.
func TestATreesFileOfAnUntrackedFileIsAnErrorNamingIt(test *testing.T) {
	test.Parallel()
	repository := newTreeTestRepository(test)
	tree := openTestTree(test, repository)
	writeTreeTestFile(test, tree.Root(), "untracked.txt", "fresh\n")
	content, found, fileError := tree.File("untracked.txt")
	if fileError == nil {
		test.Fatalf("File of an untracked file is (%q, %v, nil), want an error", content, found)
	}
	if content != nil || found {
		test.Errorf("File of an untracked file is (%q, %v) beside its error, want (nil, false)", content, found)
	}
	if !strings.Contains(fileError.Error(), "untracked.txt") {
		test.Errorf("error %q, want it to name the file", fileError)
	}
}

// A path the index holds as a gitlink is no file, so File is an error for it, a directory in a real checkout and a file
// where a canned index says there is a submodule, which only the gitlink check refuses. Mutant: File's gitlink check
// is dropped, so the bytes of a file under a gitlink's path are given.
func TestATreesFileOfAGitlinksPathIsAnError(test *testing.T) {
	test.Parallel()
	checkout := openTestTree(test, newTreeTestRepository(test))
	if content, found, fileError := checkout.File("sub"); fileError == nil {
		test.Errorf("File of a submodule's directory is (%q, %v, nil), want an error", content, found)
	}
	index := treeTestIndexLine("100644", treeTestBlob, "0", "a.txt") +
		treeTestIndexLine("160000", treeTestCommit, "0", "sub")
	canned := newTreeTestCannedRunner(index)
	tree, openError := OpenTree(test.TempDir(), canned.run)
	if openError != nil {
		test.Fatal(openError)
	}
	writeTreeTestFile(test, tree.Root(), "a.txt", "alpha\n")
	writeTreeTestFile(test, tree.Root(), "sub", "a file where the index holds a submodule\n")
	if content, found, fileError := tree.File("a.txt"); fileError != nil || !found || string(content) != "alpha\n" {
		test.Errorf("File of the tracked file is (%q, %v, %v), want its bytes", content, found, fileError)
	}
	content, found, fileError := tree.File("sub")
	if fileError == nil {
		test.Fatalf("File of a gitlink's path is (%q, %v, nil), want an error", content, found)
	}
	if content != nil || found {
		test.Errorf("File of a gitlink's path is (%q, %v) beside its error, want (nil, false)", content, found)
	}
	if !strings.Contains(fileError.Error(), "sub") {
		test.Errorf("error %q, want it to name the path", fileError)
	}
}

// A file inside a submodule, below a gitlink's path, is read: the gitlink's commit pins it, a workspace's members and
// the modules it replaces sit in submodules, and an index holds none of their files. One next to it that is under no
// gitlink and not tracked is still an error. Mutant: File refuses every file the index doesn't hold, so a workspace
// with a member in a submodule is never valued by entries.
func TestATreesFileBelowAGitlinksPathIsReadAndOneBesideItIsNot(test *testing.T) {
	test.Parallel()
	index := treeTestIndexLine("100644", treeTestBlob, "0", "a.txt") +
		treeTestIndexLine("160000", treeTestCommit, "0", "sub")
	canned := newTreeTestCannedRunner(index)
	tree, openError := OpenTree(test.TempDir(), canned.run)
	if openError != nil {
		test.Fatal(openError)
	}
	writeTreeTestFile(test, tree.Root(), "sub/go.mod", "module example.test/sub\n")
	writeTreeTestFile(test, tree.Root(), "subling/go.mod", "module example.test/subling\n")
	if content, found, fileError := tree.File("sub/go.mod"); fileError != nil ||
		!found ||
		string(content) != "module example.test/sub\n" {
		test.Errorf("File of a file below a gitlink is (%q, %v, %v), want its bytes", content, found, fileError)
	}
	if content, found, fileError := tree.File("subling/go.mod"); fileError == nil {
		test.Errorf("File of an untracked file beside a gitlink is (%q, %v, nil), want an error", content, found)
	}
}
