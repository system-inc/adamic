package main

// fastCheckVerdict is the fast-check command's verdict file, the shape run.py's `--fast-check <verdict>` wrote and
// Loom's census reads strictly (adamic-loom planner/fastcheck.go readFastCheckVerdict): version 1; darwinVet, "needed"
// when the change meets the darwin vet's inputs and "unneeded" when it doesn't; and the seconds each part of the
// check took, by its name.
type fastCheckVerdict struct {
	Version   int                `json:"version"`
	DarwinVet string             `json:"darwinVet"`
	Seconds   map[string]float64 `json:"seconds"`
}
