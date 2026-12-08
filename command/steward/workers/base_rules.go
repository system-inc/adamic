package workers

import (
	"fmt"
	"strings"

	"github.com/system-inc/steward-go/steward"

	"github.com/system-inc/adamic/command/steward/gate"
	"github.com/system-inc/adamic/internal/reads_lines"
)

// symbolicLinkMode is the mode git records a symbolic link with.
const symbolicLinkMode = "120000"

// baseRules are the executor rules of executors.txt as the change's base records it, read through git itself, never
// from the checkout: a rule is policy, and a change can't write its own. Git reads them as it reads every object of
// the change, so a checkout that borrows its objects from another repository (git's alternates, as a sealed job's
// tree does) reads them too. found is false when the base records no executors.txt.
//
// Every error it answers is a refusal, for the step to return, and none is a failure of the change: a history git
// can't read is the runner's to fix, and a base file that isn't a file or doesn't parse is the gate's, fixed at the
// base, since no change can fix the policy it is judged by.
func baseRules(change gate.Change) (rules []executorRule, found bool, readError error) {
	if strings.HasPrefix(change.Base, "-") {
		return nil, false, steward.Refuse(fmt.Sprintf("the base %q is no revision: it would read as an option",
			change.Base))
	}
	git := change.Git()
	listed, listError := git(nil, "ls-tree", "-z", "--full-tree", change.Base, "--", reads_lines.ExecutorsPath)
	if listError != nil {
		return nil, false, steward.Refuse(fmt.Sprintf("the base %s's %s can't be read from the history: %v",
			change.Base, reads_lines.ExecutorsPath, listError))
	}
	entry := strings.TrimSuffix(string(listed), "\x00")
	if entry == "" {
		return nil, false, nil
	}
	// `<mode> <type> <object>\t<path>`
	description, _, isEntry := strings.Cut(entry, "\t")
	words := strings.Fields(description)
	if !isEntry || len(words) != 3 {
		return nil, false, steward.Refuse(fmt.Sprintf("git ls-tree printed %q for the base's %s, not a tree entry",
			entry, reads_lines.ExecutorsPath))
	}
	if words[1] != "blob" || words[0] == symbolicLinkMode {
		return nil, false, steward.Refuse(fmt.Sprintf(
			"the base %s records %s as a %s of mode %s, not a file, so the gate has no rules to judge by; fix it "+
				"at the base",
			change.Base,
			reads_lines.ExecutorsPath,
			words[1],
			words[0],
		))
	}
	contents, blobsError := gate.ReadBlobs(git, []string{words[2]})
	if blobsError != nil {
		return nil, false, steward.Refuse(fmt.Sprintf("the base %s's %s can't be read from the history: %v",
			change.Base, reads_lines.ExecutorsPath, blobsError))
	}
	content, isRead := contents[words[2]]
	if !isRead {
		return nil, false, steward.Refuse(fmt.Sprintf("git cat-file gave no contents for the base %s's %s",
			change.Base, reads_lines.ExecutorsPath))
	}
	parsed, parseError := parseExecutorRules(content)
	if parseError != nil {
		return nil, false, steward.Refuse(fmt.Sprintf(
			"the base %s's %s doesn't parse, so the gate has no rules to judge by: %v; fix it at the base, since a "+
				"change can't fix the policy it is judged by",
			change.Base,
			reads_lines.ExecutorsPath,
			parseError,
		))
	}
	return parsed, true, nil
}
