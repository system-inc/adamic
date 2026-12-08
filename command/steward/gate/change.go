// Package gate is what every verify step ported from the fast gate (cloud/fast-gate/run.py) shares, so each port
// reads the change, its policy and its environment one way:
//
//   - the change a step judges, read from the runner's inputs (ReadChange), and its paths with their status and rename
//     pairs (ReadChangedPaths), each blob read through one git (ReadBlobs);
//   - a policy file read as the base records it, never from the checkout, and refused when it doesn't parse
//     (ReadPolicy), since a broken policy is the gate's to fix and never the change's;
//   - the variables run.py sets for every command it runs, with its go flags merged in and never doubled
//     (Environment, Variables, GoFlags);
//   - a place go printed, read as a file of the tree by any spelling go gives it (Place, Roots);
//   - what a step reads, declared for a listing to key it on (Inputs).
//
// A step built on it ends through steward's outcomes as run.py's exits read: a red, its exit 3, is Failed, with one
// Finding for each reason; a change it can't read, or an error of its own, is Refused, its exit 2, and never Failed,
// since nothing was judged. The steward that runs a step is built from the base, so nothing here reads the candidate
// as code: the candidate is data, read from git.
package gate

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/command/steward/renames"
	"github.com/system-inc/adamic/compiler/toolchain"
)

// Change is the change a step judges: the base and candidate commits, and the repository that holds their history.
// The candidate's checkout is the step's working directory.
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

// ReadChange reads the change from the runner's inputs: STEWARD_CANDIDATE, or the checkout's `HEAD` when that is
// unset, in STEWARD_HISTORY's repository, or the checkout's when that is unset, as the library's own preflight kit
// reads them. With no STEWARD_BASE there is no change to read, and the answer is a skip saying so, for the step to
// return: it judged nothing, and the command goes on. A candidate that can't be named is a refusal.
func ReadChange(stepContext *steward.Context) (Change, error) {
	if stepContext.Inputs.Base == nil {
		return Change{}, steward.Skip(steward.VariableBase + " is unset, so there is no change to read")
	}
	change := Change{Base: *stepContext.Inputs.Base, Repository: stepContext.WorkingDirectory}
	if stepContext.Inputs.History != nil {
		change.Repository = *stepContext.Inputs.History
		// A relative STEWARD_HISTORY is read from the project's root, as the library reads it.
		if !filepath.IsAbs(change.Repository) {
			change.Repository = filepath.Join(stepContext.WorkingDirectory, change.Repository)
		}
	}
	switch {
	case stepContext.Inputs.Candidate != nil:
		change.Candidate = *stepContext.Inputs.Candidate
	case stepContext.Inputs.History == nil:
		change.Candidate = "HEAD"
	default:
		// The history is another repository, whose `HEAD` isn't the checkout's, so the checkout's `HEAD` is named by
		// its commit.
		command := toolchain.GitCommandIn(stepContext.WorkingDirectory, "rev-parse", "--verify", "HEAD^{commit}")
		var standardError bytes.Buffer
		command.Stderr = &standardError
		head, headError := command.Output()
		if headError != nil {
			return Change{}, steward.Refuse(
				fmt.Sprintf(
					"%s is unset and the checkout's HEAD can't be read, so there is no candidate to judge: %v: %s",
					steward.VariableCandidate,
					headError,
					strings.TrimSpace(standardError.String()),
				),
			)
		}
		change.Candidate = strings.TrimSpace(string(head))
	}
	return change, nil
}
