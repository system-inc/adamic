// Package gate is what every verify step ported from the fast gate (go/command/steward/policy/run.py) shares, so each
// port reads the change, its policy and its environment one way:
//
//   - the change a step judges, read from the runner's inputs (ReadChange), and its paths with their status and rename
//     pairs (ReadChangedPaths), each blob read through one git (ReadBlobs);
//   - a policy file read as the change records it, through git, a broken one the change's own red (ReadPolicy);
//   - the variables run.py sets for every command it runs, with its go flags merged in and never doubled
//     (Environment, Variables, GoFlags);
//   - a place go printed, read as a file of the tree by any spelling go gives it (Place, Roots);
//   - what a step reads, declared for a listing to key it on (Inputs).
//
// A step built on it ends through steward's outcomes as run.py's exits read: a red, its exit 3, is Failed, with one
// Finding for each reason; a change it can't read, or an error of its own, is Refused, its exit 2, and never Failed,
// since nothing was judged. The steward that runs a step is built from the change it judges, and the tree it judges
// is the library's read-only copy of that change (JudgedRoot).
package gate

import (
	"path/filepath"
	"strings"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/renames"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// Change is the change a step judges: the base and candidate commits, and the repository that holds their history.
type Change struct {
	Base       string
	Candidate  string
	Repository string
}

// Git is git in the change's repository, with git's configuration out of reach (toolchain.GitEnvironment) and
// variables after it, such as `GIT_INDEX_FILE` for a scratch index.
func (change Change) Git(variables ...string) renames.Git {
	return renames.CommandGit(change.Repository, toolchain.GitEnvironment(variables...))
}

// CommonDirectory is the change's repository's common git directory, whole: the repository itself for a bare history,
// its .git for a checkout, and the main repository's .git for a worktree of one. Its objects directory holds the
// change's commits, which a repository that lacks them reads through git's alternates (AddWorktree, and the
// admission delta's --objects).
func (change Change) CommonDirectory() (string, error) {
	common, commonError := change.Git()(nil, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if commonError != nil {
		return "", commonError
	}
	return strings.TrimSpace(string(common)), nil
}

// ReadChange reads the change from the runner's inputs: STEWARD_BASE_COMMIT, and the candidate the library's
// Context.ChangeCommit names, STEWARD_CHANGE_COMMIT or the checkout's `HEAD` when that is unset, in
// STEWARD_GIT_REPOSITORY's repository, or the checkout's when that is unset. A Warm or a ReleaseCandidate run judges
// the base itself, named alone (libraries/nexus/source/steward/contract/Commands.md, Inputs), so its candidate is the
// base and the change is empty, whatever the checkout's `HEAD` is: Loom's fill lays a tree with no `.git` to read one
// from. With no STEWARD_BASE_COMMIT there is no change to read, and the answer is a skip saying so, for the step to
// return: it judged nothing, and the command goes on. A candidate that can't be named is a refusal.
func ReadChange(stepContext *steward.Context) (Change, error) {
	if stepContext.BaseCommit() == nil {
		return Change{}, steward.Skip(steward.VariableBaseCommit + " is unset, so there is no change to read")
	}
	change := Change{Base: *stepContext.BaseCommit(), Repository: stepContext.WorkingDirectory}
	if stepContext.GitRepository() != nil {
		change.Repository = *stepContext.GitRepository()
		// A relative STEWARD_GIT_REPOSITORY is read from the project's root, as the library reads it.
		if !filepath.IsAbs(change.Repository) {
			change.Repository = filepath.Join(stepContext.WorkingDirectory, change.Repository)
		}
	}
	switch stepContext.RunReason() {
	case report.RunReasonWarm, report.RunReasonReleaseCandidate:
		change.Candidate = change.Base
		return change, nil
	}
	candidate, named := stepContext.ChangeCommit()
	if !named {
		return Change{}, steward.Refuse(
			steward.VariableChangeCommit + " is unset and the checkout's HEAD can't be read, so there is no " +
				"candidate to judge",
		)
	}
	change.Candidate = candidate
	return change, nil
}
