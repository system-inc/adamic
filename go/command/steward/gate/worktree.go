package gate

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/system-inc/adamic/go/command/steward/renames"
)

// Worktree is a step's own checkout of one of the change's commits, a worktree of the change's repository at
// Directory, so what the step writes there, a mutant's patch, an apply's output or a build of the base's tool,
// reaches neither the checkout nor a tree another step reads. Each link is a path in it pointing at a directory
// outside it, such as a submodule the checkout holds, which a worktree holds as an empty directory, or an install the
// tree doesn't track.
type Worktree struct {
	git       renames.Git
	Directory string
	links     []string
}

// AddWorktree makes a worktree of the change's repository at directory, holding commit, the change's candidate or its
// base, detached, with no hook of the repository run, and makes each of links, by its slash-separated path in the
// worktree, a link to its target. The worktree is answered beside an error too, for its caller to remove what was made
// of it.
func AddWorktree(change Change, commit string, directory string, links map[string]string) (Worktree, error) {
	worktree := Worktree{git: change.Git()}
	if _, addError := worktree.git(nil, "-c", "core.hooksPath="+os.DevNull, "worktree", "add", "--detach", "--quiet",
		directory, commit); addError != nil {
		return worktree, addError
	}
	worktree.Directory = directory
	for _, linked := range slices.Sorted(maps.Keys(links)) {
		place := filepath.Join(directory, filepath.FromSlash(linked))
		// A submodule's place is an empty directory, or nothing when git left it out; an untracked install's is
		// nothing.
		if removeError := os.Remove(place); removeError != nil && !errors.Is(removeError, fs.ErrNotExist) {
			return worktree, removeError
		}
		if linkError := os.Symlink(links[linked], place); linkError != nil {
			return worktree, linkError
		}
		worktree.links = append(worktree.links, place)
	}
	return worktree, nil
}

// Remove takes the worktree away: each link by its name, so nothing reaches through it into what it points at, then
// the worktree, which git removes with whatever was left in it. A worktree never made has nothing to remove.
func (worktree Worktree) Remove() error {
	for _, link := range worktree.links {
		if removeError := os.Remove(link); removeError != nil && !errors.Is(removeError, fs.ErrNotExist) {
			return removeError
		}
	}
	if worktree.Directory == "" {
		return nil
	}
	_, removeError := worktree.git(nil, "worktree", "remove", "--force", worktree.Directory)
	return removeError
}
