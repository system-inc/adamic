package gate

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/system-inc/adamic/go/command/steward/renames"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// Worktree is a step's own checkout of one of the change's commits at Directory, so what the step writes there, a
// mutant's patch, an apply's output or a build of the base's tool, reaches neither the checkout nor a tree another step
// reads. Each link is a path in it pointing at a directory outside it, such as a submodule the checkout holds, which a
// checkout of the commit holds as an empty directory, or an install the tree doesn't track.
type Worktree struct {
	Directory string
	links     []string
}

// AddWorktree makes a checkout of commit, the change's candidate or its base, at directory, which must not be there:
// a repository of its own, made with no template, so it holds no hook, whose objects are borrowed from the change's
// repository through git's alternates, with that repository's shallow list, and checked out at commit, detached. Then
// it makes each of links, by its slash-separated path in the checkout, a link to its target. Nothing is written into
// the change's repository, which on Loom's integrate road is the history the runner lays, root's and read-only to the
// job, where a worktree of it couldn't be added. The checkout is answered beside an error too, for its caller to
// remove what was made of it.
func AddWorktree(change Change, commit string, directory string, links map[string]string) (Worktree, error) {
	source, commonError := change.CommonDirectory()
	if commonError != nil {
		return Worktree{}, commonError
	}
	if makeError := os.Mkdir(directory, 0o755); makeError != nil {
		return Worktree{}, makeError
	}
	worktree := Worktree{Directory: directory}
	if borrowError := borrowObjects(source, directory); borrowError != nil {
		return worktree, borrowError
	}
	git := renames.CommandGit(directory, toolchain.GitEnvironment())
	if _, checkoutError := git(nil, "checkout", "--quiet", "--detach", commit); checkoutError != nil {
		return worktree, checkoutError
	}
	for _, linked := range slices.Sorted(maps.Keys(links)) {
		if linkError := worktree.link(filepath.Join(directory, filepath.FromSlash(linked)),
			links[linked]); linkError != nil {
			return worktree, linkError
		}
	}
	return worktree, nil
}

// borrowObjects makes directory, which is there and empty, a repository of its own with no template, so it holds no
// hook, whose objects are borrowed from the git directory source's through git's alternates, with source's shallow
// list: source is only read, and git reads an alternate whoever owns it, so a history laid root's needs no
// safe.directory.
func borrowObjects(source string, directory string) error {
	git := renames.CommandGit(directory, toolchain.GitEnvironment())
	if _, initError := git(nil, "init", "--quiet", "--template="); initError != nil {
		return initError
	}
	objectsInfoDirectory := filepath.Join(directory, ".git", "objects", "info")
	alternates := []byte(filepath.Join(source, "objects") + "\n")
	if writeError := errors.Join(os.MkdirAll(objectsInfoDirectory, 0o755),
		os.WriteFile(filepath.Join(objectsInfoDirectory, "alternates"), alternates, 0o644)); writeError != nil {
		return writeError
	}
	switch shallow, readError := os.ReadFile(filepath.Join(source, "shallow")); {
	case readError == nil:
		return os.WriteFile(filepath.Join(directory, ".git", "shallow"), shallow, 0o644)
	case !errors.Is(readError, fs.ErrNotExist):
		return fmt.Errorf("the shallow list of %s can't be read: %w", source, readError)
	}
	return nil
}

// link makes place, a path in the checkout, a link to target, and keeps it for Remove to take away by its name. A
// submodule's place is an empty directory, or nothing when git left it out; an untracked install's is nothing.
func (worktree *Worktree) link(place string, target string) error {
	if removeError := os.Remove(place); removeError != nil && !errors.Is(removeError, fs.ErrNotExist) {
		return removeError
	}
	if linkError := os.Symlink(target, place); linkError != nil {
		return linkError
	}
	worktree.links = append(worktree.links, place)
	return nil
}

// Remove takes the checkout away: each link by its name, so nothing reaches through it into what it points at, then
// the directory AddWorktree made, with whatever was left in it, its own repository among it. A checkout whose
// directory was never made has nothing to remove.
func (worktree Worktree) Remove() error {
	for _, link := range worktree.links {
		if removeError := os.Remove(link); removeError != nil && !errors.Is(removeError, fs.ErrNotExist) {
			return removeError
		}
	}
	if worktree.Directory == "" {
		return nil
	}
	return os.RemoveAll(worktree.Directory)
}
