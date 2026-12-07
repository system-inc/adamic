package gate_fixture

import (
	"strings"

	"github.com/system-inc/adamic/compiler/toolchain"
)

// GoVariables are the variables a verify run hands a step that runs go: the test's own as toolchain passes them to
// any tool (`PATH`, the build cache and the home go finds it under, go's configuration file out of reach with
// `GOENV=off`), with no workspace, no module proxy and the local toolchain, so a fixture's module builds from itself
// and the standard library and nothing is fetched, and then own, each `NAME=value`, laid over them.
func GoVariables(own ...string) map[string]string {
	variables := map[string]string{}
	for _, entry := range toolchain.Environment(
		append([]string{"GOWORK=off", "GOPROXY=off", "GOTOOLCHAIN=local"}, own...)...,
	) {
		name, value, _ := strings.Cut(entry, "=")
		variables[name] = value
	}
	// The test's working directory is no tool's: a step's tools run in the fixture's checkout.
	delete(variables, "PWD")
	return variables
}
