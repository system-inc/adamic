package gate

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/renames"
)

// gitlinkMode is the mode git records a submodule's pin under.
const gitlinkMode = "160000"

// GitlinksAt is each submodule the commit pins, its slash-separated path to the commit it pins.
func GitlinksAt(git renames.Git, commit string) (map[string]string, error) {
	output, listError := git(nil, "ls-tree", "-r", "-z", "--full-tree", commit)
	if listError != nil {
		return nil, listError
	}
	gitlinks := map[string]string{}
	for entry := range strings.SplitSeq(string(output), "\x00") {
		if entry == "" {
			continue
		}
		// `<mode> <type> <object>\t<path>`
		description, entryPath, found := strings.Cut(entry, "\t")
		words := strings.Fields(description)
		if !found || len(words) != 3 {
			return nil, fmt.Errorf("git ls-tree printed %q, not a tree entry", entry)
		}
		if words[0] == gitlinkMode {
			gitlinks[entryPath] = words[2]
		}
	}
	return gitlinks, nil
}

// SubmoduleLinks are the links a worktree of one of the change's commits holds: each of gitlinks' submodules, to the
// checkout's at root, since a worktree holds a submodule as an empty directory and the module's go.work and replace
// lines read them.
func SubmoduleLinks(root string, gitlinks map[string]string) map[string]string {
	links := map[string]string{}
	for submodule := range gitlinks {
		links[submodule] = filepath.Join(root, filepath.FromSlash(submodule))
	}
	return links
}
