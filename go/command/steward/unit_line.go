package main

import "github.com/system-inc/adamic/go/command/steward/gate"

// unitLine is one line the units command prints, the shape of run.py's `--list-units --with-inputs` line that Loom's
// planner parses (adamic-loom planner/phases.go, phaseLine): the unit, a verify step's name as `verify --step` takes
// it, and what the step reads, for the planner to key it on.
type unitLine struct {
	Unit   string      `json:"unit"`
	Inputs gate.Inputs `json:"inputs"`
}
