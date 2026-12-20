package gate

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/internal/submodules"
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

// JudgedRoot is the directory of the tree the step judges: the change's read-only copy, or the checkout when no
// change commit is named. A copy that can't be made is the refusal or hold the library answers, which ends the step
// that way whatever it returns. On the copy, tracked answers the library's listing of it (listTracked).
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

// listTracked gives the change's copy at root its tracked files from the library's own listing of the copy
// (steward.Context.ChangeFiles), the one source of what the judged tree tracks, so a step's tracked.Files on the copy
// answers the change's own paths. The listing names a submodule's files under its path and no gitlink, so each
// submodule the copy's own .gitmodules names folds to the one gitlink entry git lists for it (tracked.Listed). The
// copy holds no `.git` and is never written, and neither the checkout nor the history is asked: the checkout isn't the
// change's tree, and the library has already read the history. A listing that can't be read is the refusal or hold
// the library answers, and one that can't be folded refuses the step, since what it judges by the tracked files would
// be judged on nothing.
func listTracked(stepContext *steward.Context, root string) error {
	files, filesError := stepContext.ChangeFiles()
	if filesError != nil {
		return filesError
	}
	var gitlinks []string
	if slices.Contains(files, submodules.FileName) {
		content, readError := os.ReadFile(filepath.Join(root, submodules.FileName))
		if readError != nil {
			return steward.Refuse(fmt.Sprintf("the change's %s can't be read: %v", submodules.FileName, readError))
		}
		declared, parseError := submodules.Parse(content)
		if parseError != nil {
			return steward.Refuse(fmt.Sprintf("the change's %s doesn't parse: %v", submodules.FileName, parseError))
		}
		for _, submodule := range declared {
			gitlinks = append(gitlinks, submodule.Path)
		}
	}
	if listedError := tracked.Listed(root, files, gitlinks); listedError != nil {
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
