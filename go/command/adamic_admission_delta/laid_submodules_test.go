package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// laidRoad is a checkout laid as Loom's integrate road lays one, and the history beside it: root is a repository at
// the base, whose cohere and cohere's TypeScript are plain files laid at the base's pins with no repository of their
// own, and modules is the history's modules directory, holding cohere's repository and, under it, a TypeScript's
// holding only the pin the candidate moves TypeScript to. Each revision pins cohere: base at the laid pin, coheresMoved
// at another cohere whose TypeScript is still the laid one, and bothMoved at a third cohere pinning another
// TypeScript.
type laidRoad struct {
	root, modules                string
	base, coheresMoved           string
	bothMoved                    string
	laidCohere, laidTypeScript   string
	movedCohere, movedTypeScript string
}

// committed makes dir a repository when it isn't one, writes files into it and pins each of gitlinks' paths at its
// commit, and commits them, answering the commit.
func committed(test *testing.T, dir string, files map[string]string, gitlinks map[string]string) string {
	test.Helper()
	if _, statError := os.Stat(filepath.Join(dir, ".git")); statError != nil {
		for _, gitArguments := range [][]string{
			{"init", "-q"},
			{"config", "user.email", "test@example.invalid"},
			{"config", "user.name", "Test"},
		} {
			if _, gitError := git(dir, gitArguments...); gitError != nil {
				test.Fatal(gitError)
			}
		}
	}
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if writeError := errors.Join(
			os.MkdirAll(filepath.Dir(path), 0o755),
			os.WriteFile(path, []byte(content), 0o644),
		); writeError != nil {
			test.Fatal(writeError)
		}
		if _, gitError := git(dir, "add", name); gitError != nil {
			test.Fatal(gitError)
		}
	}
	for path, commit := range gitlinks {
		if _, gitError := git(dir, "update-index", "--add", "--cacheinfo", "160000,"+commit+","+path); gitError != nil {
			test.Fatal(gitError)
		}
	}
	if _, gitError := git(dir, "commit", "-qm", "a commit"); gitError != nil {
		test.Fatal(gitError)
	}
	commit, gitError := git(dir, "rev-parse", "HEAD")
	if gitError != nil {
		test.Fatal(gitError)
	}
	return commit
}

// writeFiles writes each of files under dir, making their directories.
func writeFiles(test *testing.T, dir string, files map[string]string) {
	test.Helper()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if writeError := errors.Join(
			os.MkdirAll(filepath.Dir(path), 0o755),
			os.WriteFile(path, []byte(content), 0o644),
		); writeError != nil {
			test.Fatal(writeError)
		}
	}
}

// bareClone is a bare clone of source at target, as the history lays a module: a git directory and no work tree.
func bareClone(test *testing.T, source, target string) {
	test.Helper()
	if makeError := os.MkdirAll(filepath.Dir(target), 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	_, gitError := git(filepath.Dir(target), "clone", "--quiet", "--bare", "--no-local", source, target)
	if gitError != nil {
		test.Fatal(gitError)
	}
}

func newLaidRoad(test *testing.T) laidRoad {
	test.Helper()
	var road laidRoad
	// Each TypeScript a repository of its own, so the history's holds the moved pin alone.
	laidTypeScript, movedTypeScript := test.TempDir(), test.TempDir()
	road.laidTypeScript = committed(test, laidTypeScript, map[string]string{"lib.d.ts": "laid\n"}, nil)
	road.movedTypeScript = committed(test, movedTypeScript, map[string]string{"lib.d.ts": "moved\n"}, nil)
	cohere := test.TempDir()
	cohereGitmodules := "[submodule \"TypeScript\"]\n\tpath = libraries/typescript_go\n" +
		"\turl = https://example.invalid/TypeScript.git\n"
	road.laidCohere = committed(test, cohere, map[string]string{".gitmodules": cohereGitmodules, "go.mod": "laid\n"},
		map[string]string{"libraries/typescript_go": road.laidTypeScript})
	coheresMovedPin := committed(test, cohere, map[string]string{"go.mod": "moved alone\n"},
		map[string]string{"libraries/typescript_go": road.laidTypeScript})
	road.movedCohere = committed(test, cohere, map[string]string{"go.mod": "moved\n"},
		map[string]string{"libraries/typescript_go": road.movedTypeScript})
	road.root = test.TempDir()
	adamicGitmodules := "[submodule \"cohere\"]\n\tpath = libraries/cohere\n" +
		"\turl = https://example.invalid/cohere.git\n"
	road.coheresMoved = committed(test, road.root, map[string]string{".gitmodules": adamicGitmodules},
		map[string]string{"libraries/cohere": coheresMovedPin})
	road.bothMoved = committed(test, road.root, map[string]string{"go.mod": "both moved\n"},
		map[string]string{"libraries/cohere": road.movedCohere})
	// The base last, so the checkout's `HEAD` is the base, as the road lays it.
	road.base = committed(test, road.root, map[string]string{"go.mod": "base\n"},
		map[string]string{"libraries/cohere": road.laidCohere})
	writeFiles(test, filepath.Join(road.root, "libraries", "cohere"), map[string]string{
		".gitmodules":                      cohereGitmodules,
		"go.mod":                           "laid\n",
		"libraries/typescript_go/lib.d.ts": "laid\n",
	})
	history := test.TempDir()
	road.modules = filepath.Join(history, "modules")
	bareClone(test, cohere, filepath.Join(road.modules, "cohere"))
	bareClone(test, movedTypeScript, filepath.Join(road.modules, "cohere", "modules", "TypeScript"))
	return road
}

// readLaid is the content of the file at path under tree, failing the test when it can't be read.
func readLaid(test *testing.T, tree, path string) string {
	test.Helper()
	content, readError := os.ReadFile(filepath.Join(tree, filepath.FromSlash(path)))
	if readError != nil {
		test.Fatalf("%s in the laid revision: %v", path, readError)
	}
	return string(content)
}

// isLinkTo fails the test unless path is a link to target.
func isLinkTo(test *testing.T, path, target string) {
	test.Helper()
	if linked, readLinkError := os.Readlink(path); readLinkError != nil || linked != target {
		test.Fatalf("%s links to %q (%v), want the checkout's laid files at %s", path, linked, readLinkError, target)
	}
}

// On Loom's integrate road the checkout's cohere and its TypeScript are files laid at the base's pins with no
// repository of their own, and the box holds no mirror. A revision pinning cohere where it is laid, the common case of
// a change that moves no pin, lays the checkout's own files there, a link and nothing copied, with no history to read,
// and its cleanup removes the link alone. Mutant: build.go, checkoutPinnedFrom, `} else if places.laid == sha {` made
// `} else if false {`, and the revision isn't laid, its pin in no repository this box holds.
func TestPinnedSubmoduleComesFromTheFilesLaidAtIt(test *testing.T) {
	test.Parallel()
	road := newLaidRoad(test)
	tree, cleanup, layError := layRevisionFrom(road.root, test.TempDir(), road.base, "base", "", nil)
	if layError != nil {
		test.Fatalf("laying the base, whose cohere is laid at its pin: %v", layError)
	}
	laidCohere := filepath.Join(road.root, "libraries", "cohere")
	isLinkTo(test, filepath.Join(tree, "libraries", "cohere"), laidCohere)
	if got := readLaid(test, tree, "libraries/cohere/libraries/typescript_go/lib.d.ts"); got != "laid\n" {
		test.Fatalf("the base's TypeScript reads %q, want the laid one's", got)
	}
	cleanup()
	if got := readLaid(test, laidCohere, "libraries/typescript_go/lib.d.ts"); got != "laid\n" {
		test.Fatalf("after the cleanup the checkout's laid TypeScript reads %q, want it as it was laid", got)
	}
}

// A change that moves cohere's pin, and its TypeScript's, finds neither laid: each comes from the history's own
// repository for it, cohere's at <modules>/cohere and its TypeScript's under that one's modules/, a checkout whose
// objects are the history's, read through alternates. Mutant: build.go, checkoutPinnedFrom, `if places.modules != ""
// {` made `if false {`, and the revision isn't laid, its pin in no repository this box holds.
func TestPinnedSubmoduleComesFromTheHistorysModules(test *testing.T) {
	test.Parallel()
	road := newLaidRoad(test)
	tree, cleanup, layError := layRevisionFrom(road.root, test.TempDir(), road.bothMoved, "moved", road.modules, nil)
	if layError != nil {
		test.Fatalf("laying a revision that moves cohere and its TypeScript: %v", layError)
	}
	defer cleanup()
	for _, laid := range []struct{ path, pin, file, content string }{
		{"libraries/cohere", road.movedCohere, "libraries/cohere/go.mod", "moved\n"},
		{"libraries/cohere/libraries/typescript_go", road.movedTypeScript,
			"libraries/cohere/libraries/typescript_go/lib.d.ts", "moved\n"},
	} {
		directory := filepath.Join(tree, filepath.FromSlash(laid.path))
		if head, gitError := git(directory, "rev-parse", "HEAD"); gitError != nil || head != laid.pin {
			test.Fatalf("%s is at %q (%v), want the moved pin %s", laid.path, head, gitError, laid.pin)
		}
		if got := readLaid(test, tree, laid.file); got != laid.content {
			test.Fatalf("%s reads %q, want the moved pin's %q", laid.file, got, laid.content)
		}
	}
	if _, statError := os.Stat(filepath.Join(road.modules, "cohere", "worktrees")); !os.IsNotExist(statError) {
		test.Fatalf("the history's cohere was written to (it has worktrees/): %v", statError)
	}
}

// A change that moves cohere and not its TypeScript lays cohere from the history and the TypeScript from the files
// laid in the checkout's cohere, which are at the TypeScript pin of the cohere laid there, read from the history's
// cohere; the history's TypeScript holds only the moved pin. Mutant: build.go, layRevisionFrom, `if cohereLaid != ""
// {` made `if false {`, and the TypeScript isn't laid, its pin in no repository this box holds.
func TestPinnedNestedSubmoduleComesFromTheFilesLaidAtIt(test *testing.T) {
	test.Parallel()
	road := newLaidRoad(test)
	tree, cleanup, layError := layRevisionFrom(road.root, test.TempDir(), road.coheresMoved, "moved", road.modules, nil)
	if layError != nil {
		test.Fatalf("laying a revision that moves cohere and keeps its TypeScript: %v", layError)
	}
	defer cleanup()
	if got := readLaid(test, tree, "libraries/cohere/go.mod"); got != "moved alone\n" {
		test.Fatalf("cohere's go.mod reads %q, want the moved pin's", got)
	}
	isLinkTo(test, filepath.Join(tree, "libraries", "cohere", "libraries", "typescript_go"),
		filepath.Join(road.root, "libraries", "cohere", "libraries", "typescript_go"))
}

// A pin neither laid nor in the history, with no mirror holding it, is the box's gap: the run is void, never the
// change's red, and the pin is named with every place looked in. Mutant: build.go, checkoutPinnedFrom, the error's
// `%w: ` and errorVoid left off, and the run isn't void.
func TestPinnedSubmoduleNoPlaceHoldsIsTheBoxsGap(test *testing.T) {
	test.Parallel()
	road := newLaidRoad(test)
	empty := test.TempDir()
	_, _, layError := layRevisionFrom(road.root, test.TempDir(), road.bothMoved, "moved",
		filepath.Join(test.TempDir(), "modules"), []string{empty})
	laidCohere := filepath.Join(road.root, "libraries", "cohere")
	if layError == nil ||
		!errors.Is(layError, errorVoid) ||
		!strings.Contains(layError.Error(), "cohere at "+road.movedCohere+" is in no repository this box holds") ||
		!strings.Contains(layError.Error(), laidCohere+" (not a repository of its own, its files laid at "+
			road.laidCohere+")") ||
		!strings.Contains(layError.Error(), "cohere (absent)") ||
		!strings.Contains(layError.Error(), filepath.Join(empty, "cohere.git")+" (absent)") {
		test.Fatalf("a pin no place holds: %v, want the run void and every place looked in named", layError)
	}
}
