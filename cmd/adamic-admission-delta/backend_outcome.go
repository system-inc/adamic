package main

import "strings"

// backendOutcome is one side of a ruled backend divergence: a run's exact stdout and stderr and its exit code.
type backendOutcome struct {
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	ExitCode int    `json:"exit_code"`
}

// ran says a run is exactly this outcome: no execution error, and the same exit code, stdout and stderr, once the
// outcome's {root} is the checkout the run judged, root, as a held stop's row writes it: a native stop that names its
// program's file names it in the run's own scratch directory.
func (outcome backendOutcome) ran(observation observation, root string) bool {
	rooted := func(output string) string { return strings.ReplaceAll(output, "{root}", root) }
	return observation.Error == "" &&
		observation.Exit == outcome.ExitCode &&
		observation.Stdout == rooted(outcome.Stdout) &&
		observation.Stderr == rooted(outcome.Stderr)
}
