package gate_fixture

import (
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// GoVariables are the variables a verify run hands a step that runs go: the test's own as toolchain passes them to any
// tool (`PATH`, the build cache and the home go finds it under, go's configuration file out of reach with
// `GOENV=off`), less the machine's settings that decide what go builds (decidingVariables), then no workspace, no
// module proxy and the local toolchain, so a fixture's module builds from itself and the standard library, nothing is
// fetched, and a run recorded on one machine replays the same on another; and then own, each `NAME=value`, laid over
// them.
func GoVariables(own ...string) map[string]string {
	variables := map[string]string{}
	for _, entry := range toolchain.Environment() {
		name, value, _ := strings.Cut(entry, "=")
		if !slices.Contains(decidingVariables, name) {
			variables[name] = value
		}
	}
	for _, entry := range append([]string{"GOWORK=off", "GOPROXY=off", "GOTOOLCHAIN=local"}, own...) {
		name, value, _ := strings.Cut(entry, "=")
		variables[name] = value
	}
	// The test's working directory is no tool's: a step's tools run in the fixture's checkout.
	delete(variables, "PWD")
	return variables
}

// GitVariables are the variables a step's git runs with in a test that runs the machine's git: git's environment from
// toolchain, which reads no configuration but the repository's own, so nothing of the machine's git reaches it.
func GitVariables() map[string]string {
	variables := map[string]string{}
	for _, entry := range toolchain.GitEnvironment() {
		name, value, _ := strings.Cut(entry, "=")
		variables[name] = value
	}
	return variables
}
