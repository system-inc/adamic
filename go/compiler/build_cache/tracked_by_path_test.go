package build_cache

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
)

// byPathCheckout is a repository holding a name of each kind git can be asked for: tracked files and folders, one with
// a glob character, a file deleted from the working copy, a link to a folder, files nobody tracks, and two submodules
// inside a folder, one with a git directory of its own and one without.
func byPathCheckout(test *testing.T) string {
	test.Helper()
	module := test.TempDir()
	write(test, module, "deep/inner.c", "int inner;\n")
	gitIn(test, module, "init", "-q")
	gitIn(test, module, "add", ".")
	gitIn(test, module, "commit", "-q", "-m", "module")
	root, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	for _, name := range []string{"source/a.c", "source/deep/b.c", "sources.c", "glob*.c", "source/deleted.c"} {
		write(test, root, name, "int "+name+";\n")
	}
	if symlinkError := os.Symlink("deep", filepath.Join(root, "source", "link")); symlinkError != nil {
		test.Fatal(symlinkError)
	}
	gitIn(test, root, "init", "-q")
	gitIn(test, root, "add", ".")
	gitIn(test, root, "commit", "-q", "-m", "tree")
	for _, name := range []string{"library/own", "library/bare"} {
		gitIn(test, root, "-c", "protocol.file.allow=always", "submodule", "add", "-q", module, name)
	}
	gitIn(test, root, "commit", "-q", "-m", "modules")
	if removeError := os.Remove(filepath.Join(root, "library", "bare", ".git")); removeError != nil {
		test.Fatal(removeError)
	}
	if removeError := os.Remove(filepath.Join(root, "source", "deleted.c")); removeError != nil {
		test.Fatal(removeError)
	}
	for _, name := range []string{"globbed.c", "source/stray.c", "source/leftovers/stray.c", "library/own/stray.c"} {
		write(test, root, name, "int stray;\n")
	}
	return root
}

// byPathName is a name of byPathCheckout, asked for as a directory or not, and whether the tree carries it.
type byPathName struct {
	name      string
	directory bool
	want      bool
}

// byPathNames are byPathCheckout's names, of every kind git can be asked for.
func byPathNames() []byPathName {
	return []byPathName{
		{"source/a.c", false, true},
		{"source/deep/b.c", false, true},
		{"source/deleted.c", false, true},
		{"source/deep", true, true},
		{"source/deep", false, false},
		{"source", true, true},
		{"glob*.c", false, true},
		{"globbed.c", false, false},
		{"source/stray.c", false, false},
		{"source/leftovers", true, false},
		{"source/leftovers/stray.c", false, false},
		{"nowhere/at/all.c", false, false},
		{"source/link", false, true},
		{"source/link/b.c", false, true},
		{"library/own", true, true},
		{"library/own/deep/inner.c", false, true},
		{"library/own/stray.c", false, false},
		{"library/bare", true, true},
		{"library/bare/deep/inner.c", false, true},
		{"library/bare/deep", true, true},
	}
}

// listedOf are the paths the repository at root was asked for, sorted.
func listedOf(root string) []string {
	files := repositoryAt(root)
	files.mutex.Lock()
	defer files.mutex.Unlock()
	return slices.Sorted(maps.Keys(files.listed))
}

// Asking git by path gives every name the answer a listing of the whole repository does: a name asked for alone, one
// in a folder asked for before it, and one with everything asked for. A name below a submodule with no git directory
// of its own, or reached through a link, counts, though git answers nothing of it, as it does of a name nobody tracks.
// Mutants: a name taken for untracked with git never asked; nothing asked above a name git lists nothing at, and a name
// below the bare submodule or the link, asked for alone, is untracked; a name git listed nothing at in a folder asked
// for before it taken for untracked, and one below either entry in that folder is.
// Not parallel: repositories is the process's.
func TestGitAskedByPathSaysWhatTheWholeListingSays(test *testing.T) {
	root := byPathCheckout(test)
	test.Cleanup(forgetTracked)
	for _, row := range byPathNames() {
		for asked, before := range map[string][]string{
			"alone":                       nil,
			"after its folder":            {"source", "library"},
			"after the whole repository":  {"."},
			"after its neighbour's asked": {"sources.c", "source/a.c"},
		} {
			forgetTracked()
			files := repositoryAt(root)
			files.mutex.Lock()
			files.listLocked(before)
			files.mutex.Unlock()
			if got := Tracked(root, filepath.Join(root, row.name), row.directory); got != row.want {
				test.Errorf("%s (a directory: %t), asked %s: tracked %t, want %t", row.name, row.directory, asked, got,
					row.want)
			}
		}
	}
}

// A key asks git of what it declares and nothing else, so an edit of another file changes nothing git answered, and a
// file added to a declared folder moves the key. Mutant: a folder's answer read for the folder's own name alone, and
// the added file moves nothing.
// Not parallel: repositories is the process's.
func TestAKeyAsksGitOfWhatItDeclaresAlone(test *testing.T) {
	root := byPathCheckout(test)
	test.Cleanup(forgetTracked)
	inputs := Inputs{Name: "by path", Files: []string{"source", "glob*.c"}}
	keyed := func() string {
		test.Helper()
		forgetTracked()
		key, keyError := Key(root, inputs)
		if keyError != nil {
			test.Fatal(keyError)
		}
		return key
	}
	before := keyed()
	if listed := listedOf(root); !slices.Equal(listed, []string{"glob*.c", "source"}) {
		test.Errorf("the key asked git of %q, want what it declares alone", listed)
	}
	write(test, root, "sources.c", "int edited;\n")
	gitIn(test, root, "add", "sources.c")
	if keyed() != before {
		test.Error("an edit of a file the key doesn't declare moved it")
	}
	write(test, root, "source/deep/new.c", "int new;\n")
	if keyed() != before {
		test.Error("a file nobody tracks yet moved the key")
	}
	gitIn(test, root, "add", "source/deep/new.c")
	if keyed() == before {
		test.Error("a tracked file added to a declared folder didn't move the key")
	}
}

// A name inside a submodule is known by the submodule's own entry, asked for by the path .gitmodules gives it, so no
// folder above it is listed. A link is named nowhere, so a name through one asks for the folders above it, up to the
// link. Mutant: the submodules not asked for by name, and library/bare/deep is asked for.
// Not parallel: repositories is the process's.
func TestANameInASubmoduleListsNoFolderAboveIt(test *testing.T) {
	root := byPathCheckout(test)
	test.Cleanup(forgetTracked)
	for name, want := range map[string][]string{
		"library/bare/deep/inner.c": {"library/bare", "library/bare/deep/inner.c", "library/own"},
		"source/link/b.c":           {"library/bare", "library/own", "source/link", "source/link/b.c"},
	} {
		forgetTracked()
		if !Tracked(root, filepath.Join(root, name), false) {
			test.Errorf("%s isn't tracked", name)
		}
		if listed := listedOf(root); !slices.Equal(listed, want) {
			test.Errorf("%s asked git of %q, want %q", name, listed, want)
		}
	}
}

// One path git refuses fails the whole run it's in, which says nothing of the others. So a failed run is never read as
// git listing nothing: everything counts from then on, as where git can't answer at all, and no file is valued by the
// index's id. Mutant: a failed run read as an answer, and a tracked file beside the refused path is untracked.
// Not parallel: repositories is the process's.
func TestARunOfGitThatFailsNeverReadsAsNothingTracked(test *testing.T) {
	root := byPathCheckout(test)
	forgetTracked()
	test.Cleanup(forgetTracked)
	time.Sleep(1100 * time.Millisecond) // past the margin a clean file must be older than
	files := repositoryAt(root)
	files.mutex.Lock()
	files.listLocked([]string{"source/a.c", ""})
	failed := files.all
	files.mutex.Unlock()
	if !failed {
		test.Fatal("git refused an empty path, and the repository doesn't say it couldn't answer")
	}
	name := filepath.Join(root, "source", "a.c")
	if !Tracked(root, name, false) || !Tracked(root, filepath.Join(root, "globbed.c"), false) {
		test.Error("a name reads as untracked after git failed")
	}
	info, statError := os.Lstat(name)
	if statError != nil {
		test.Fatal(statError)
	}
	if _, _, clean := cleanObject(root, name, info); clean {
		test.Error("a file is valued by the index's id after git failed")
	}
}

// Tests that run in parallel ask one repository at once, and what git was asked for grows as they do. Eight goroutines
// each go through every name from a place of their own, some asking for its folder first, and each name has the answer
// and each file the value it has asked for alone.
// Mutants: a name taken for untracked with git never asked. Tracked, objectOf, dirtyOf, askListed or askDirty taking no
// lock, which is the race detector's to show.
// Not parallel: repositories is the process's.
func TestManyAskingAtOnceGetTheAnswersOfOneAskingAlone(test *testing.T) {
	root := byPathCheckout(test)
	test.Cleanup(forgetTracked)
	write(test, root, "source/a.c", "int edited;\n")
	time.Sleep(1100 * time.Millisecond) // past the margin a clean file must be older than, so git is asked of each
	names := byPathNames()
	valueOf := func(name string) string {
		path := filepath.Join(root, name)
		info, statError := os.Lstat(path)
		if statError != nil || !info.Mode().IsRegular() {
			return "no file"
		}
		value, gitValueError := gitValue(root, path, info)
		if gitValueError != nil {
			return gitValueError.Error()
		}
		return value
	}
	alone := map[string]string{}
	for _, row := range names {
		forgetTracked()
		alone[row.name] = valueOf(row.name)
	}
	const askers = 8
	for range 5 {
		forgetTracked()
		start := make(chan struct{})
		var group sync.WaitGroup
		for asker := range askers {
			group.Go(func() {
				<-start
				for step := range names {
					row := names[(asker*len(names)/askers+step)%len(names)]
					path := filepath.Join(root, row.name)
					switch asker % 4 {
					case 1:
						askListed(root, []string{filepath.Dir(path)})
					case 2:
						askDirty(root, []string{path, filepath.Join(root, "sources.c")})
					}
					if got := Tracked(root, path, row.directory); got != row.want {
						test.Errorf("%s (a directory: %t), asked among others: tracked %t, want %t", row.name,
							row.directory, got, row.want)
					}
					if got := valueOf(row.name); got != alone[row.name] {
						test.Errorf("%s, asked among others, is valued %q, want %q as alone", row.name, got,
							alone[row.name])
					}
				}
			})
		}
		close(start)
		group.Wait()
	}
}
