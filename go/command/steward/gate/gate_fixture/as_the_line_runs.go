package gate_fixture

import (
	"maps"

	"github.com/system-inc/steward-go/source/steward"
)

// AsTheLineRuns is a copy of variables with the runner's variables as Loom's line hands a step: the change's base, the
// steward built from it, and no candidate named, so the tree a step judges is the checkout's.
func AsTheLineRuns(variables map[string]string, base string) map[string]string {
	ran := maps.Clone(variables)
	if ran == nil {
		ran = map[string]string{}
	}
	ran[steward.VariableBase] = base
	ran[steward.VariableBuiltFrom] = string(steward.BuiltFromBase)
	return ran
}
