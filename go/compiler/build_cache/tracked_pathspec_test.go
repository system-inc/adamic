package build_cache

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// pathspecCheckout is a repository holding a file of each shape a pathspec can bite (Keys' condition 1 on #0g4eykb): a
// name with a space, a name with a glob character beside a file the glob would match, a file deleted from the working
// copy, a file modified there, a clean file, and a submodule, module, whose gitlink is no file. Everything is edited
// more than a second before it returns, so the racy-clean margin (cleanObject) passes every file and only git's answer
// says which differ.
func pathspecCheckout(test *testing.T) string {
	test.Helper()
	module := test.TempDir()
	write(test, module, "inner.c", "int inner;\n")
	gitIn(test, module, "init", "-q")
	gitIn(test, module, "add", ".")
	gitIn(test, module, "commit", "-q", "-m", "module")
	root, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	for _, name := range []string{"clean.c", "a b.c", "glob*.c", "globber.c", "deleted.c", "modified.c"} {
		write(test, root, name, "int "+name+";\n")
	}
	gitIn(test, root, "init", "-q")
	gitIn(test, root, "add", ".")
	gitIn(test, root, "commit", "-q", "-m", "tree")
	gitIn(test, root, "-c", "protocol.file.allow=always", "submodule", "add", "-q", module, "module")
	gitIn(test, root, "commit", "-q", "-m", "module")
	write(test, root, "a b.c", "int spaced;\n")
	write(test, root, "globber.c", "int globbed;\n")
	write(test, root, "modified.c", "int modified;\n")
	if removeError := os.Remove(filepath.Join(root, "deleted.c")); removeError != nil {
		test.Fatal(removeError)
	}
	// Each edit's change time is now, which the margin reads as possibly unchanged since git looked: it must be over a
	// second before the listing, so the answer is git's alone.
	time.Sleep(1100 * time.Millisecond)
	return root
}

// diffFilesAnswers are what the repository at root knows of which files differ from its index: every path git was
// asked of, and the dirty ones among them.
func diffFilesAnswers(root string) (asked []string, dirty []string) {
	files := repositoryAt(root)
	files.mutex.Lock()
	defer files.mutex.Unlock()
	for name := range files.asked {
		asked = append(asked, name)
	}
	for name, isDirty := range files.dirty {
		if isDirty {
			dirty = append(dirty, name)
		}
	}
	slices.Sort(asked)
	slices.Sort(dirty)
	return asked, dirty
}

// git is asked which files differ from the index of the files a key values alone, each by a literal pathspec: the
// space and the glob character name their own files, a deleted file and a modified one are dirty, a clean one isn't,
// a gitlink is never asked, and a dirty file no key valued is never asked, so it's never stat'd for a key that doesn't
// read it. A file asked of alone, later, is answered then. Mutants: the pathspec dropped (every dirty file of the tree
// is answered, globber.c among them), and the pathspec read as a glob (glob*.c's ask answers globber.c too).
// Not parallel: repositories is the process's.
func TestDiffFilesIsAskedOfTheValuedFilesAlone(test *testing.T) {
	root := pathspecCheckout(test)
	forgetTracked()
	test.Cleanup(forgetTracked)
	valued := []string{"clean.c", "a b.c", "glob*.c", "deleted.c", "modified.c", "module"}
	names := []string{}
	for _, name := range valued {
		names = append(names, filepath.Join(root, name))
	}
	askDirty(root, names)
	asked, dirty := diffFilesAnswers(root)
	if want := []string{"a b.c", "clean.c", "deleted.c", "glob*.c", "modified.c"}; !slices.Equal(asked, want) {
		test.Errorf("git was asked of %q, want %q: the valued files, never the gitlink", asked, want)
	}
	if want := []string{"a b.c", "deleted.c", "modified.c"}; !slices.Equal(dirty, want) {
		test.Errorf("git called %q dirty, want %q", dirty, want)
	}
	if !repositoryAt(root).dirtyOf("globber.c") {
		test.Error("globber.c, edited and asked of alone, reads clean")
	}
}

// A file a key values that differs from the index is valued by its bytes, never by the index's id of what it held,
// whether the key asked git of it in a batch (Key over a declared file) or alone (a read set's content entry valued
// outside one). Mutant: git's dirty answers dropped, so the edited file is valued as the index holds it.
// Not parallel: repositories is the process's.
func TestADirtyValuedFileIsValuedByItsBytes(test *testing.T) {
	root := pathspecCheckout(test)
	test.Cleanup(forgetTracked)
	for _, name := range []string{"modified.c", "a b.c"} {
		forgetTracked()
		path := filepath.Join(root, name)
		info, statError := os.Lstat(path)
		if statError != nil {
			test.Fatal(statError)
		}
		content, readError := os.ReadFile(path)
		if readError != nil {
			test.Fatal(readError)
		}
		got, gitValueError := gitValue(root, path, info)
		if gitValueError != nil {
			test.Fatal(gitValueError)
		}
		if want := "false " + blobId(content, 40); got != want {
			test.Errorf("%s, edited, is valued %q, want its bytes' %q", name, got, want)
		}
	}
	forgetTracked()
	inputs := Inputs{Name: "pathspec", Files: []string{"modified.c", "clean.c"}}
	edited, keyError := Key(root, inputs)
	if keyError != nil {
		test.Fatal(keyError)
	}
	write(test, root, "modified.c", "int 4modified;\n")
	time.Sleep(1100 * time.Millisecond)
	forgetTracked()
	again, keyError := Key(root, inputs)
	if keyError != nil {
		test.Fatal(keyError)
	}
	if edited == again {
		test.Error("a key over a dirty declared file didn't move when its bytes did")
	}
}

// A file edited before git listed the index and staged after, before a key values it, is valued by its bytes: git calls
// it clean, against an index that moved, and the id listed first is what it held before the edit. It's asked in a batch
// (a b.c) or alone (modified.c). So is an edited file git was told since to stop comparing with its index (globber.c).
// Mutants: the entry listed again compared with nothing, so the staged files are valued as the index held them; the tag
// unread, so globber.c is.
// Not parallel: repositories is the process's.
func TestAFileStagedAfterTheListingIsValuedByItsBytes(test *testing.T) {
	root := pathspecCheckout(test)
	forgetTracked()
	test.Cleanup(forgetTracked)
	for _, name := range []string{"a b.c", "clean.c", "modified.c", "globber.c"} {
		if !Tracked(root, filepath.Join(root, name), false) {
			test.Fatalf("git doesn't list %s", name)
		}
	}
	gitIn(test, root, "add", "modified.c", "a b.c")
	gitIn(test, root, "update-index", "--assume-unchanged", "globber.c")
	askDirty(root, []string{filepath.Join(root, "a b.c"), filepath.Join(root, "clean.c")})
	if repositoryAt(root).dirtyOf("clean.c") {
		test.Error("clean.c, whose entry never moved, reads dirty")
	}
	for _, name := range []string{"a b.c", "modified.c", "globber.c"} {
		path := filepath.Join(root, name)
		info, statError := os.Lstat(path)
		if statError != nil {
			test.Fatal(statError)
		}
		content, readError := os.ReadFile(path)
		if readError != nil {
			test.Fatal(readError)
		}
		got, gitValueError := gitValue(root, path, info)
		if gitValueError != nil {
			test.Fatal(gitValueError)
		}
		if want := "false " + blobId(content, 40); got != want {
			test.Errorf("%s is valued %q, want its bytes' %q", name, got, want)
		}
	}
}
