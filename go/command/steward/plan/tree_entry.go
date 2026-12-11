package plan

import (
	"fmt"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/renames"
)

// treeEntry is one entry of a commit's tree: its mode, its object and its path.
type treeEntry struct {
	mode   string
	object string
	path   string
}

// isBlob says the entry is a file or a symbolic link, and not a submodule's commit.
func (entry treeEntry) isBlob() bool {
	return entry.mode != "160000"
}

// treeAt is every entry of commit's tree, recursively, gitlinks included.
func treeAt(git renames.Git, commit string) ([]treeEntry, error) {
	output, listError := git(nil, "ls-tree", "-r", "-z", "--full-tree", commit)
	if listError != nil {
		return nil, listError
	}
	var entries []treeEntry
	for line := range strings.SplitSeq(string(output), "\x00") {
		if line == "" {
			continue
		}
		// `<mode> <type> <object>\t<path>`
		description, path, found := strings.Cut(line, "\t")
		words := strings.Fields(description)
		if !found || len(words) != 3 {
			return nil, fmt.Errorf("git ls-tree printed %q, not a tree entry", line)
		}
		entries = append(entries, treeEntry{mode: words[0], object: words[2], path: path})
	}
	return entries, nil
}

// policyEntry is the index among a tree's entries of the policy file at policyPath, tried at each of
// gate.BasePolicyPaths in turn, so a base from before the layout move is read where it holds the policy; -1 when the
// tree holds it at none.
func policyEntry(entries []treeEntry, policyPath string) int {
	for _, each := range gate.BasePolicyPaths(policyPath) {
		if index := slices.IndexFunc(entries, func(entry treeEntry) bool { return entry.path == each }); index >= 0 {
			return index
		}
	}
	return -1
}
