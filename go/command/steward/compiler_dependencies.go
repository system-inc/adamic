package main

import (
	"fmt"
	"strings"

	"github.com/system-inc/steward-go/source/steward"
)

// compilerDependenciesCommand prints the compiler map of the checkout, as run.py's `--compiler-dependencies` printed
// its census for Loom's planner (adamic-loom planner/plan.go, CompilerDependencies): every key a planner makes reads
// it, so a change to a compiler package reruns each package whose tests depend on it.
const compilerDependenciesCommand = "compiler-dependencies"

// runCompilerDependencies is the compiler-dependencies command: the map compiler_census.Map derives for the checkout
// (tools.compilerMap), written as compiler_census.MapPath holds it, `{"version": 1, "packages": {...}, "launchers":
// {...}}`, the version-1 shape Loom's planner reads its version and packages from. The map is derived and never read
// from the committed file, which a change could leave stale or edit by hand to narrow its own keys' compiler inputs;
// the two are the same bytes whenever go/internal/compiler_census's TestTheCompilerMapIsGenerated passes at the tree.
// Nothing is written until the whole map is, so a refusal leaves standard output empty.
func runCompilerDependencies(arguments []string, environment steward.Environment, tools projectCommandTools) error {
	if len(arguments) > 0 {
		return fmt.Errorf(
			"%s takes no arguments, and was given %s",
			compilerDependenciesCommand,
			strings.Join(arguments, " "),
		)
	}
	compilerMap, mapError := tools.compilerMap(environment.WorkingDirectory)
	if mapError != nil {
		return fmt.Errorf("the compiler map can't be derived: %w", mapError)
	}
	encoded, encodeError := compilerMap.Encoded()
	if encodeError != nil {
		return encodeError
	}
	_, writeError := environment.StandardOutput.Write(encoded)
	return writeError
}
