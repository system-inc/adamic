package gate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// Each test lays Loom's integrate road in small: a checkout whose submodule libraries/inner is files laid with no
// repository of their own, as the runner lays the candidate's tree, and a bare history beside it, the change's
// repository, whose modules directory holds the submodules' repositories, a nested one under its parent's, as the
// runner lays them.

// roadSubmodule is libraries/inner's two commits and a submodule of its own: at its first commit a file alone, and at
// its second the file edited and nested/deep pinned, declared under the name Deep, as cohere declares TypeScript.
type roadSubmodule struct {
	inner  gate_fixture.Repository
	deep   gate_fixture.Repository
	first  string
	second string
}

// newRoadSubmodule makes libraries/inner's repository and its nested one.
func newRoadSubmodule(test *testing.T) roadSubmodule {
	test.Helper()
	deep := gate_fixture.NewRepository(test)
	deepHead := deep.Commit(map[string]string{"deep.txt": "deep\n"})
	inner := gate_fixture.NewRepository(test)
	first := inner.Commit(map[string]string{"inner.txt": "first\n"})
	if makeError := os.MkdirAll(filepath.Join(inner.Root, "nested", "deep"), 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	inner.Git("update-index", "--add", "--cacheinfo", "160000,"+deepHead+",nested/deep")
	second := inner.Commit(map[string]string{
		"inner.txt":   "second\n",
		".gitmodules": "[submodule \"Deep\"]\n\tpath = nested/deep\n\turl = ../deep.git\n",
	})
	return roadSubmodule{inner: inner, deep: deep, first: first, second: second}
}

// roadCheckout makes the checkout: a base pinning libraries/inner at laid, and a candidate pinning it at pinned,
// declared under the name Inner, with the files of laid's tree written at libraries/inner with no repository of their
// own and the checkout's `HEAD` at whichever of the two commits laid is, as the runner lays a tree at the commit its
// `HEAD` names. It answers the checkout and the candidate.
func roadCheckout(test *testing.T, submodule roadSubmodule, laid string, pinned string) (gate_fixture.Repository,
	string) {
	test.Helper()
	made := gate_fixture.NewRepository(test)
	if makeError := os.MkdirAll(filepath.Join(made.Root, "libraries", "inner"), 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	made.Git("update-index", "--add", "--cacheinfo", "160000,"+laid+",libraries/inner")
	base := made.Commit(map[string]string{
		"README.md":   "base\n",
		".gitmodules": "[submodule \"Inner\"]\n\tpath = libraries/inner\n\turl = ../inner.git\n",
	})
	made.Git("update-index", "--cacheinfo", "160000,"+pinned+",libraries/inner")
	candidate := made.Commit(map[string]string{"README.md": "candidate\n"})
	if laid != pinned {
		made.Git("checkout", "--quiet", "--detach", base)
	}
	laidFile := map[string]string{submodule.first: "first\n", submodule.second: "second\n"}[laid]
	if writeError := os.WriteFile(filepath.Join(made.Root, "libraries", "inner", "inner.txt"), []byte(laidFile),
		0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return made, candidate
}

// roadHistory is the change's repository as the runner lays it: a bare history of made, its modules directory holding
// Inner's repository cloned bare from inner and, under that one's, Deep's from deep, each left out when "".
func roadHistory(test *testing.T, made gate_fixture.Repository, inner string, deep string) string {
	test.Helper()
	history := filepath.Join(test.TempDir(), "adamic.git")
	made.Git("clone", "--quiet", "--bare", made.Root, history)
	if inner != "" {
		made.Git("clone", "--quiet", "--bare", inner, filepath.Join(history, "modules", "Inner"))
	}
	if deep != "" {
		made.Git("clone", "--quiet", "--bare", deep, filepath.Join(history, "modules", "Inner", "modules", "Deep"))
	}
	return history
}

// A checkout whose laid files are at the pin the candidate names lends them to the candidate's worktree as a link,
// whose files read through it, and removing the worktree takes the link away by its name and leaves the files whole.
// Mutant: laid files never taken as at the pin, and the worktree looks in the history's modules, which this history
// doesn't hold, so the step says not now.
func TestLaySubmodulesLinksTheFilesLaidAtThePin(test *testing.T) {
	test.Parallel()
	submodule := newRoadSubmodule(test)
	made, candidate := roadCheckout(test, submodule, submodule.first, submodule.first)
	change := Change{Candidate: candidate, Repository: roadHistory(test, made, "", "")}
	directory := filepath.Join(test.TempDir(), "candidate")
	worktree, addError := AddWorktree(change, candidate, directory, nil)
	test.Cleanup(func() { removeWorktree(test, worktree) })
	if addError != nil {
		test.Fatal(addError)
	}
	if layError := worktree.LaySubmodules(change, made.Root); layError != nil {
		test.Fatalf("the files laid at the pin weren't lent to the worktree: %v", layError)
	}
	place := filepath.Join(directory, "libraries", "inner")
	if target, readError := os.Readlink(place); readError != nil ||
		target != filepath.Join(made.Root, "libraries", "inner") {
		test.Errorf("the worktree's libraries/inner links to %q (%v), want the checkout's laid files", target,
			readError)
	}
	if read, readError := os.ReadFile(filepath.Join(place, "inner.txt")); readError != nil ||
		string(read) != "first\n" {
		test.Errorf("the worktree's libraries/inner/inner.txt reads %q (%v), want the laid file", read, readError)
	}
	if removeError := worktree.Remove(); removeError != nil {
		test.Fatal(removeError)
	}
	if read, readError := os.ReadFile(filepath.Join(made.Root, "libraries", "inner", "inner.txt")); readError != nil ||
		string(read) != "first\n" {
		test.Errorf("the laid libraries/inner/inner.txt reads %q (%v) once the worktree is removed", read, readError)
	}
}

// A pin the laid files aren't at is checked out in the worktree from the history's modules, the module's repository
// under its declared name, and its own submodule from that repository's modules, so the worktree holds each at the pin
// its parent names. Mutants: the nested submodule's repository looked for beside its parent's rather than under it,
// and the store read by the submodule's path in place of its name; each says not now.
func TestLaySubmodulesChecksOutAPinOnlyTheHistorysModulesHold(test *testing.T) {
	test.Parallel()
	submodule := newRoadSubmodule(test)
	made, candidate := roadCheckout(test, submodule, submodule.first, submodule.second)
	change := Change{Candidate: candidate,
		Repository: roadHistory(test, made, submodule.inner.Root, submodule.deep.Root)}
	directory := filepath.Join(test.TempDir(), "candidate")
	worktree, addError := AddWorktree(change, candidate, directory, nil)
	test.Cleanup(func() { removeWorktree(test, worktree) })
	if addError != nil {
		test.Fatal(addError)
	}
	if layError := worktree.LaySubmodules(change, made.Root); layError != nil {
		test.Fatalf("the pin the history's modules hold wasn't checked out: %v", layError)
	}
	place := filepath.Join(directory, "libraries", "inner")
	if information, statError := os.Lstat(place); statError != nil || !information.IsDir() {
		test.Fatalf("the worktree's libraries/inner is %v (%v), want a checkout of its own", information, statError)
	}
	for file, want := range map[string]string{"inner.txt": "second\n", "nested/deep/deep.txt": "deep\n"} {
		if read, readError := os.ReadFile(filepath.Join(place, filepath.FromSlash(file))); readError != nil ||
			string(read) != want {
			test.Errorf("the worktree's libraries/inner/%s reads %q (%v), want %q", file, read, readError, want)
		}
	}
	if read, readError := os.ReadFile(filepath.Join(made.Root, "libraries", "inner", "inner.txt")); readError != nil ||
		string(read) != "first\n" {
		test.Errorf("the laid libraries/inner/inner.txt reads %q (%v), want it untouched", read, readError)
	}
	if removeError := worktree.Remove(); removeError != nil {
		test.Fatal(removeError)
	}
	if _, statError := os.Lstat(directory); !os.IsNotExist(statError) {
		test.Errorf("the worktree is still at %s after its removal (%v)", directory, statError)
	}
}

// A pin neither the laid files nor the history's modules hold says not now, naming each place looked in and why:
// the laid files at their own pin, and the history's repository for the submodule absent, or present and lacking the
// pin. Mutant: the store's holding of the pin left unasked, and a store that lacks it reads as one that holds it and
// fails to check it out.
func TestLaySubmodulesSaysEveryPlaceItLookedWhenNoneHoldsThePin(test *testing.T) {
	test.Parallel()
	submodule := newRoadSubmodule(test)
	made, candidate := roadCheckout(test, submodule, submodule.first, submodule.second)
	// A repository of libraries/inner's name that never held the candidate's pin.
	stale := gate_fixture.NewRepository(test)
	stale.Commit(map[string]string{"inner.txt": "stale\n"})
	for _, example := range []struct {
		name  string
		inner string
		store string
	}{
		{name: "no modules", inner: "", store: "absent"},
		{name: "a store lacking the pin", inner: stale.Root, store: "lacks it"},
	} {
		history := roadHistory(test, made, example.inner, "")
		change := Change{Candidate: candidate, Repository: history}
		directory := filepath.Join(test.TempDir(), "candidate")
		worktree, addError := AddWorktree(change, candidate, directory, nil)
		if addError != nil {
			test.Fatal(addError)
		}
		layError := worktree.LaySubmodules(change, made.Root)
		if removeError := worktree.Remove(); removeError != nil {
			test.Fatal(removeError)
		}
		if layError == nil {
			test.Errorf("%s: the worktree was laid, want not now", example.name)
			continue
		}
		for _, words := range []string{
			candidate + " pins libraries/inner at " + submodule.second + ", and no place this box holds lays it",
			filepath.Join(made.Root, "libraries", "inner") + " (files laid with no repository, at " +
				submodule.first + ")",
			// The history as git names it, its links read, so only its end is compared.
			filepath.Join(filepath.Base(history), "modules", "Inner") + " (" + example.store + ")",
			"a box that lays its submodules at their pins can judge it",
		} {
			if !strings.Contains(layError.Error(), words) {
				test.Errorf("%s: the refusal doesn't say %q\n%v", example.name, words, layError)
			}
		}
	}
}

// removeWorktree removes a test's worktree as the test ends, whatever it ended on, a second removal finding nothing.
func removeWorktree(test *testing.T, worktree Worktree) {
	if removeError := worktree.Remove(); removeError != nil {
		test.Error(removeError)
	}
}
