package gate_fixture

import (
	"maps"
	"strings"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"
)

// Integrating is a copy of variables with the runner's variables as Loom's integrate door hands a step: an Integrate
// of the change commit named onto the base, so the step judges the change's tree the library copies from git's
// objects (gate.JudgedRoot), while the checkout may stand anywhere. The library reads the change from git, and a step
// asks git of it, so git's configuration is held out of reach as toolchain holds it (GitVariables).
func Integrating(variables map[string]string, base string, candidate string) map[string]string {
	integrating := maps.Clone(variables)
	if integrating == nil {
		integrating = map[string]string{}
	}
	for name, value := range GitVariables() {
		if strings.HasPrefix(name, "GIT_") || name == "LC_ALL" {
			integrating[name] = value
		}
	}
	integrating[steward.VariableRunReason] = string(report.RunReasonIntegrate)
	integrating[steward.VariableBaseCommit] = base
	integrating[steward.VariableChangeCommit] = candidate
	return integrating
}
