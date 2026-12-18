package gate

import (
	"fmt"

	"github.com/system-inc/steward-go/source/steward"
)

// PolicyFolder is the gate's policy's home: executors.txt, tools.txt, unit-needs.json, darwin-legs and the rest.
const PolicyFolder = "go/command/steward/policy/"

// ReadPolicy reads the policy file at policyPath, slash-separated from the root, as the change records it, through
// steward's History, and parses it with parse. The change is named by its full commit name, ReadChange's Candidate.
// The steward that judges a change is built from that change, so the policy is the change's too: a change that
// loosens what its gate counts is held by the review of its guarded paths on Loom's integrate road (#vm2kj56), never
// by reading the base here.
//
// found is false when the change records nothing at policyPath, and the step says what no policy means for it. A
// history that can't be read is a refusal, the runner's to fix; a policy the change records as anything but a file, or
// one that doesn't parse, is the change's own red, a plain error that fails the step, since the change can fix it.
func ReadPolicy[Policy any](
	change Change,
	policyPath string,
	parse func(content []byte) (Policy, error),
) (policy Policy, found bool, readError error) {
	return ReadPolicyAt(change, change.Candidate, policyPath, parse)
}

// ReadPolicyAt reads the policy file at policyPath as commit, one of the change's, records it, as ReadPolicy reads the
// candidate's. A step reads the base's only to compare it with the change's, such as a key that holds the union of
// both sides' reads, so a change widens what it is keyed on and never narrows it; the change is judged by its own.
func ReadPolicyAt[Policy any](
	change Change,
	commit string,
	policyPath string,
	parse func(content []byte) (Policy, error),
) (policy Policy, found bool, readError error) {
	history, openError := steward.OpenHistory(change.Repository)
	if openError != nil {
		return policy, false, steward.Refuse(
			fmt.Sprintf("the history can't be opened to read %s's %s: %v", commit, policyPath, openError),
		)
	}
	file, found, fileError := history.File(commit, policyPath)
	if fileError != nil {
		return policy, false, steward.Refuse(
			fmt.Sprintf("%s's %s can't be read from the history: %v", commit, policyPath, fileError),
		)
	}
	if !found {
		return policy, false, nil
	}
	if file.Mode != steward.ModeRegular && file.Mode != steward.ModeExecutable {
		return policy, false, fmt.Errorf(
			"%s records %s as a %s, not a file, so the gate has no policy to judge it by",
			commit,
			policyPath,
			file.Mode,
		)
	}
	parsed, parseError := parse(file.Content)
	if parseError != nil {
		return policy, false, fmt.Errorf(
			"%s's %s doesn't parse, so the gate has no policy to judge it by: %w",
			commit,
			policyPath,
			parseError,
		)
	}
	return parsed, true, nil
}

// RefuseDeletedPolicy is how a step ends that would skip for want of the policy at policyPath, a file or a directory
// the change doesn't hold: refused, exit 2, when the change's base holds it, since the change deleted what the step
// judges it by, and nil when the base holds nothing there either, for the step to skip as it would. The deletion is a
// git fact read from the base's tree, never the base's policy, so the step still judges the change by its own. Without
// it a change that deleted executors.txt would skip every step its rules route, and land unjudged.
func RefuseDeletedPolicy(change Change, policyPath string) error {
	history, openError := steward.OpenHistory(change.Repository)
	if openError != nil {
		return steward.Refuse(
			fmt.Sprintf("the history can't be opened to read whether the base held %s: %v", policyPath, openError),
		)
	}
	_, held, fileError := history.File(change.Base, policyPath)
	if fileError != nil {
		return steward.Refuse(
			fmt.Sprintf("the base %s's %s can't be read from the history: %v", change.Base, policyPath, fileError),
		)
	}
	if !held {
		return nil
	}
	return steward.Refuse(fmt.Sprintf("the change deletes %s, which its base %s holds, so nothing it judges by is "+
		"left and the step judges nothing; a change edits the policy it is judged by and never deletes it", policyPath,
		change.Base))
}
