package gate

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/renames"
	"github.com/system-inc/adamic/go/compiler/toolchain"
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

// CheckoutHolds answers nil when the checkout at root holds each submodule as a repository at the commit the
// candidate pins, and otherwise the NotNow that says which it doesn't: a box that lays the candidate's submodules
// can judge what the step runs, and this one can't give a worktree the files they build with.
func CheckoutHolds(root string, gitlinks map[string]string) error {
	for _, submodule := range slices.Sorted(maps.Keys(gitlinks)) {
		directory := filepath.Join(root, filepath.FromSlash(submodule))
		// Without its own .git, git run in the directory would answer for the repository around it.
		if _, statError := os.Lstat(filepath.Join(directory, ".git")); statError != nil {
			return steward.NotNow(fmt.Sprintf("the checkout holds no repository at %s, which the candidate pins at "+
				"%s, so a worktree of the candidate has no %s to build with; a box that lays the candidate's "+
				"submodules can judge it", submodule, gitlinks[submodule], submodule))
		}
		head, headError := renames.CommandGit(directory, toolchain.GitEnvironment())(nil, "rev-parse", "--verify",
			"HEAD^{commit}")
		if headError != nil {
			return steward.NotNow(fmt.Sprintf("the checkout's %s has no commit to read (%v), so a worktree of the "+
				"candidate has no %s to build with; a box that lays the candidate's submodules can judge it", submodule,
				headError, submodule))
		}
		if laid := strings.TrimSpace(string(head)); laid != gitlinks[submodule] {
			return steward.NotNow(fmt.Sprintf("the checkout holds %s at %s, and the candidate pins it at %s, so a "+
				"worktree of the candidate would build with another %s; a box that lays the candidate's submodules "+
				"can judge it", submodule, laid, gitlinks[submodule], submodule))
		}
	}
	return nil
}
