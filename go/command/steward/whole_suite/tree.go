package whole_suite

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/renames"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// submoduleDepthMost bounds how many submodules down the copy goes: Adamic pins cohere, which pins TypeScript, two
// levels, and the runner lays a history's modules four deep (loom-node's SubmoduleDepth), so a chain past that is
// one no history holds.
const submoduleDepthMost = 4

// copyCommit makes tree a repository of its own at commit, its files written by git's checkout, writable as a laid
// tree's are: a .git made with no template, so it holds no hook, whose objects are borrowed from the history's through
// git's alternates and whose shallow list is the history's, so nothing is written into the history, which is the
// runner's and read-only, and no git runs in it. Each submodule the commit pins is then made the same way at its
// path, at its pin, borrowing the objects of the repository the runner lays for it under the history's modules
// directory by its .gitmodules name, and its own submodules after it, level by level (copyLevel).
//
// A commit or a pin the history doesn't hold, a submodule with no name, or a name that would reach out of the modules
// directory is refused, since nothing is fetched; a box that can't write the scratch, or has no git, holds the run.
func copyCommit(history string, commit string, tree string) error {
	if makeError := os.Mkdir(tree, 0o755); makeError != nil {
		return steward.NotNow(fmt.Sprintf("this box can't make the tree to copy %s into: %v", commit, makeError))
	}
	return copyLevel(history, commit, tree, tree, 0)
}

// copyLevel makes directory, inside the tree at top, a repository at commit borrowing gitDirectory's objects, then
// each submodule commit pins (copyLevel again), depth levels below the tree's own.
func copyLevel(gitDirectory string, commit string, directory string, top string, depth int) error {
	objects := filepath.Join(gitDirectory, "objects")
	if information, statError := os.Stat(objects); statError != nil || !information.IsDir() {
		return steward.Refuse(fmt.Sprintf("%s holds no objects to copy %s from (%v)", gitDirectory, commit,
			statError))
	}
	git := renames.CommandGit(directory, toolchain.GitEnvironment())
	if _, initError := git(nil, "init", "--quiet", "--template="); initError != nil {
		return gitFailure(fmt.Sprintf("a repository can't be made at %s", directory), initError)
	}
	dotGit := filepath.Join(directory, ".git")
	objectsInfoDirectory := filepath.Join(dotGit, "objects", "info")
	if writeError := errors.Join(os.MkdirAll(objectsInfoDirectory, 0o755), os.WriteFile(filepath.Join(
		objectsInfoDirectory, "alternates"), []byte(objects+"\n"), 0o644)); writeError != nil {
		return steward.NotNow(fmt.Sprintf("this box can't write %s's alternates: %v", directory, writeError))
	}
	switch shallow, readError := os.ReadFile(filepath.Join(gitDirectory, "shallow")); {
	case readError == nil:
		if writeError := os.WriteFile(filepath.Join(dotGit, "shallow"), shallow, 0o644); writeError != nil {
			return steward.NotNow(fmt.Sprintf("this box can't write %s's shallow list: %v", directory, writeError))
		}
	case !errors.Is(readError, os.ErrNotExist):
		return steward.Refuse(fmt.Sprintf("%s's shallow list can't be read: %v", gitDirectory, readError))
	}
	if _, checkoutError := git(nil, "checkout", "--quiet", "--detach", commit); checkoutError != nil {
		return gitFailure(fmt.Sprintf("%s can't be checked out at %s from %s's objects", commit, directory,
			gitDirectory), checkoutError)
	}
	gitlinks, gitlinksError := gate.GitlinksAt(git, "HEAD")
	if gitlinksError != nil {
		return gitFailure(fmt.Sprintf("the submodules %s pins can't be read", commit), gitlinksError)
	}
	if len(gitlinks) == 0 {
		return nil
	}
	if depth >= submoduleDepthMost {
		return steward.Refuse(fmt.Sprintf("%s pins submodules %d levels down, and the runner lays a history's "+
			"modules %d deep", commit, depth+1, submoduleDepthMost))
	}
	names, namesError := submoduleNames(git)
	if namesError != nil {
		return namesError
	}
	for _, path := range slices.Sorted(maps.Keys(gitlinks)) {
		name, named := names[path]
		if !named {
			return steward.Refuse(fmt.Sprintf("%s pins a submodule at %s, and its .gitmodules names none there, so "+
				"its repository in the history can't be found", commit, path))
		}
		if !filepath.IsLocal(name) {
			return steward.Refuse(fmt.Sprintf("%s's .gitmodules names the submodule at %s %q, which isn't a path "+
				"inside the history's modules", commit, path, name))
		}
		submodule := filepath.Join(directory, filepath.FromSlash(path))
		if placeError := insideTree(submodule, top); placeError != nil {
			return placeError
		}
		if copyError := copyLevel(filepath.Join(gitDirectory, "modules", name), gitlinks[path], submodule, top,
			depth+1); copyError != nil {
			return copyError
		}
	}
	return nil
}

// submoduleNames are the .gitmodules names of the checkout git runs in, by each submodule's path, read from that file
// alone with no include followed.
func submoduleNames(git renames.Git) (map[string]string, error) {
	listed, listError := git(nil, "config", "--no-includes", "--file", ".gitmodules", "--null", "--get-regexp",
		`^submodule\..*\.path$`)
	if listError != nil {
		return nil, gitFailure("the checkout's .gitmodules can't be read", listError)
	}
	names := map[string]string{}
	for entry := range bytes.SplitSeq(listed, []byte{0}) {
		key, path, found := strings.Cut(string(entry), "\n")
		if !found {
			continue
		}
		names[path] = strings.TrimSuffix(strings.TrimPrefix(key, "submodule."), ".path")
	}
	return names, nil
}

// insideTree refuses a submodule's directory unless it is a directory inside top reached through no link, since a
// checkout writes there and a link the commit tracks could point anywhere.
func insideTree(directory string, top string) error {
	resolved, resolveError := filepath.EvalSymlinks(directory)
	resolvedTop, topError := filepath.EvalSymlinks(top)
	if joined := errors.Join(resolveError, topError); joined != nil {
		return steward.Refuse(fmt.Sprintf("the submodule's directory %s can't be read: %v", directory, joined))
	}
	expected, relativeError := filepath.Rel(top, directory)
	if relativeError != nil || resolved != filepath.Join(resolvedTop, expected) {
		return steward.Refuse(fmt.Sprintf("the submodule's directory %s is reached through a link, and its "+
			"checkout is written only inside the tree", directory))
	}
	return nil
}

// gitFailure is what a git the copy ran and that failed answers: the run held when git never ran, as a box without it
// can't, and refused when git ran and refused, since then the history or the commit is what it couldn't read.
func gitFailure(what string, failure error) error {
	var gitError *renames.GitError
	if errors.As(failure, &gitError) && gitError.ExitCode == -1 {
		return steward.NotNow(fmt.Sprintf("%s: git couldn't run on this box: %v", what, failure))
	}
	return steward.Refuse(fmt.Sprintf("%s: %v", what, failure))
}
