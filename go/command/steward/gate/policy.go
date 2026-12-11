package gate

import (
	"fmt"
	"strings"

	"github.com/system-inc/steward-go/source/steward"
)

// PolicyFolder is the gate's policy's home: executors.txt, tools.txt, unit-needs.json, darwin-legs and the rest.
const PolicyFolder = "go/command/steward/policy/"

// FormerPolicyFolder is where the policy sat before the layout move (#bbx919d) took it to PolicyFolder. The policy
// is read at the base, and the base of the landing that carries the move holds it here, so for that one landing a
// reader of the base's policy tries PolicyFolder first and this after it. The landing after it drops this.
const FormerPolicyFolder = "cloud/fast-gate/"

// BasePolicyPaths are the paths a base may hold the policy file at policyPath under, in the order a reader tries
// them: policyPath, and for a file of PolicyFolder its spelling in FormerPolicyFolder after it.
func BasePolicyPaths(policyPath string) []string {
	if inside, found := strings.CutPrefix(policyPath, PolicyFolder); found {
		return []string{policyPath, FormerPolicyFolder + inside}
	}
	return []string{policyPath}
}

// ReadPolicy reads the policy file at policyPath, slash-separated from the root, as the change's base records it,
// through steward's History and never from the checkout, and parses it with parse. The base is named by its full
// commit name, as the runner hands it in STEWARD_BASE. A policy is the gate's rule over the change, so the change
// can't write its own: a rule it adds counts from the landing after it.
//
// found is false when the base records nothing at any of BasePolicyPaths(policyPath), and the step says what no
// policy means for it; the first path the base holds is the one read. Every error it answers is a refusal, for the
// step to return: a history that can't be read is the runner's to fix, and a base file that isn't a file or doesn't
// parse is the gate's, fixed at the base, since no change can fix it for itself. None is a failure of the change.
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
	// readPath is the first of BasePolicyPaths the base holds: the file read, and the one each refusal after names.
	var file steward.File
	readPath := ""
	for _, each := range BasePolicyPaths(policyPath) {
		read, foundHere, fileError := history.File(change.Base, each)
		if fileError != nil {
			return policy, false, steward.Refuse(
				fmt.Sprintf("the base %s's %s can't be read from the history: %v", change.Base, each, fileError),
			)
		}
		if foundHere {
			file, found, readPath = read, true, each
			break
		}
	}
	if !found {
		return policy, false, nil
	}
	if file.Mode != steward.ModeRegular && file.Mode != steward.ModeExecutable {
		return policy, false, steward.Refuse(
			fmt.Sprintf(
				"the base %s records %s as a %s, not a file, so the gate has no policy to judge by; fix it at the base",
				change.Base,
				readPath,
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
				readPath,
				parseError,
			),
		)
	}
	return parsed, true, nil
}
