package gate

import (
	"fmt"

	"github.com/system-inc/steward-go/source/steward"
)

// ReadPolicy reads the policy file at policyPath, slash-separated from the root, as the change's base records it,
// through steward's History and never from the checkout, and parses it with parse. The base is named by its full
// commit name, as the runner hands it in STEWARD_BASE. A policy is the gate's rule over the change, so the change
// can't write its own: a rule it adds counts from the landing after it.
//
// found is false when the base records nothing at policyPath, and the step says what no policy means for it. Every
// error it answers is a refusal, for the step to return: a history that can't be read is the runner's to fix, and a
// base file that isn't a file or doesn't parse is the gate's, fixed at the base, since no change can fix it for
// itself. None is a failure of the change.
func ReadPolicy[Policy any](
	change Change,
	policyPath string,
	parse func(content []byte) (Policy, error),
) (policy Policy, found bool, readError error) {
	history, openError := steward.OpenHistory(change.Repository)
	if openError != nil {
		return policy, false, steward.Refuse(
			fmt.Sprintf("the history can't be opened to read the base's %s: %v", policyPath, openError),
		)
	}
	file, found, fileError := history.File(change.Base, policyPath)
	if fileError != nil {
		return policy, false, steward.Refuse(
			fmt.Sprintf("the base %s's %s can't be read from the history: %v", change.Base, policyPath, fileError),
		)
	}
	if !found {
		return policy, false, nil
	}
	if file.Mode != steward.ModeRegular && file.Mode != steward.ModeExecutable {
		return policy, false, steward.Refuse(
			fmt.Sprintf(
				"the base %s records %s as a %s, not a file, so the gate has no policy to judge by; fix it at the base",
				change.Base,
				policyPath,
				file.Mode,
			),
		)
	}
	parsed, parseError := parse(file.Content)
	if parseError != nil {
		return policy, false, steward.Refuse(
			fmt.Sprintf(
				"the base %s's %s doesn't parse, so the gate has no policy to judge by: %v; fix it at the base, "+
					"since a change can't fix the policy it is judged by",
				change.Base,
				policyPath,
				parseError,
			),
		)
	}
	return parsed, true, nil
}
