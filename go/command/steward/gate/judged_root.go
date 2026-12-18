package gate

import (
	"path/filepath"

	"github.com/system-inc/steward-go/source/steward"
)

// A step judges the change's tree, which the library copies once a run from git's own objects into the run's scratch,
// submodules at their gitlinks, every file read-only (steward.Context.ChangeTree). The checkout a runner lays holds
// only what the steward's own build reads (copy_paths.go), so a step never reads the checkout as the change: it reads
// the tree at JudgedRoot, and runs the tools that read that tree inside it (InJudgedTree). The copy holds no `.git`, so
// anything a step asks of git it asks the change's repository (Change.Git), and a tool can't move what a later step
// judges, since nothing in the copy is writable. With no STEWARD_CHANGE_COMMIT the tree judged is the checkout itself,
// as a person runs verify in their own.

// judgedTreeRole names the change's tree in the words a refusal of InJudgedTree says.
const judgedTreeRole = "the change's tree"

// JudgedRoot is the directory of the tree the step judges: the change's read-only copy, or the checkout when no
// change commit is named. A copy that can't be made is the refusal or hold the library answers, which ends the step
// that way whatever it returns.
func JudgedRoot(stepContext *steward.Context) (string, error) {
	tree, treeError := stepContext.ChangeTree()
	if treeError != nil {
		return "", treeError
	}
	root := tree.Name()
	if closeError := tree.Close(); closeError != nil {
		return "", closeError
	}
	return root, nil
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
