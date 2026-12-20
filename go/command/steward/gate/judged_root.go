package gate

import (
	"fmt"
	"path/filepath"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/tests/helpers/tracked"
)

// A step judges the change's tree, which the library copies once a run from git's own objects into the run's scratch,
// submodules at their gitlinks, every file read-only (steward.Context.ChangeTree). The checkout a runner lays holds
// only what the steward's own build reads (copy_paths.go), so a step never reads the checkout as the change: it reads
// the tree at JudgedRoot, and runs the tools that read that tree inside it (InJudgedTree). The copy holds no `.git`, so
// anything a step asks of git it asks the change's repository (Change.Git), save the copy's tracked files, which the
// library lists (listTracked), and a tool can't move what a later step judges, since nothing in the copy is writable.
// With no STEWARD_CHANGE_COMMIT the tree judged is the checkout itself, as a person runs verify in their own.

// judgedTreeRole names the change's tree in the words a refusal of InJudgedTree says.
const judgedTreeRole = "the change's tree"

// gitModes are git's own spellings of the modes the library names an entry of a tree's listing by.
var gitModes = map[steward.Mode]string{
	steward.ModeRegular:    "100644",
	steward.ModeExecutable: "100755",
	steward.ModeSymlink:    "120000",
	steward.ModeGitlink:    "160000",
}

// JudgedRoot is the directory of the tree the step judges: the change's read-only copy, or the checkout when no
// change commit is named. A copy that can't be made is the refusal or hold the library answers, which ends the step
// that way whatever it returns. On the copy, tracked answers the library's entries for it (listTracked).
func JudgedRoot(stepContext *steward.Context) (string, error) {
	tree, treeError := stepContext.ChangeTree()
	if treeError != nil {
		return "", treeError
	}
	root := tree.Name()
	if closeError := tree.Close(); closeError != nil {
		return "", closeError
	}
	if filepath.Clean(root) == filepath.Clean(stepContext.WorkingDirectory) {
		return root, nil
	}
	if listError := listTracked(stepContext, root); listError != nil {
		return "", listError
	}
	return root, nil
}

// listTracked gives the change's copy at root its tracked files from the library's own entries for the copy
// (steward.Context.ChangeEntries), the one source of what the judged tree tracks: each file and link with its mode and
// blob, and each submodule as one gitlink naming its pin, as git ls-tree -r lists the change. A step's tracked.Files on
// the copy then answers exactly what git answers for a checkout of the change (tracked.Listed). The copy holds no
// `.git` and is never written, and neither the checkout nor the history is asked: the checkout isn't the change's
// tree, and the library has already read the history. Entries that can't be read are the refusal or hold the library
// answers, and ones tracked can't take refuse the step, since what it judges by the tracked files would be judged on
// nothing.
func listTracked(stepContext *steward.Context, root string) error {
	listed, entriesError := stepContext.ChangeEntries()
	if entriesError != nil {
		return entriesError
	}
	entries := make([]tracked.Entry, 0, len(listed))
	for _, entry := range listed {
		mode, known := gitModes[entry.Mode]
		if !known {
			return steward.Refuse(fmt.Sprintf(
				"the change's entry %s has the mode %s, which a tree's listing never holds",
				entry.Path,
				entry.Mode,
			))
		}
		entries = append(entries, tracked.Entry{Mode: mode, Object: entry.Object, Path: entry.Path})
	}
	if listedError := tracked.Listed(root, entries); listedError != nil {
		return steward.Refuse(fmt.Sprintf("the change's tracked files can't be listed: %v", listedError))
	}
	return nil
}

// InJudgedTree runs judge with every tool the step runs meanwhile running in the tree it judges (JudgedRoot), handed
// that tree's directory, and answers what judge answers. A tool's Directory is then relative to that tree, and the
// tree's path is taken out of what each tool says, as the project's root is. On the checkout itself the tools run where
// they always do.
func InJudgedTree(stepContext *steward.Context, judge func(root string) error) error {
	root, rootError := JudgedRoot(stepContext)
	if rootError != nil {
		return rootError
	}
	if filepath.Clean(root) == filepath.Clean(stepContext.WorkingDirectory) {
		return judge(root)
	}
	return stepContext.InTree(judgedTreeRole, root, func() error { return judge(root) })
}
