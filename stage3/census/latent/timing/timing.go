// Package timing records sequential latent unit costs separately from findings.
package timing

import (
	"encoding/json"
	"io"
	"syscall"
)

type UnitTime struct {
	File        string  `json:"file"`
	Where       string  `json:"where"`
	WallSeconds float64 `json:"wall_seconds"`
	CpuSeconds  float64 `json:"cpu_seconds"`
}

func NewUnitTimer(output io.Writer) *UnitTimer { return &UnitTimer{json.NewEncoder(output)} }

func processCpuSeconds() float64 {
	var usage syscall.Rusage
	if getrusageError := syscall.Getrusage(syscall.RUSAGE_SELF, &usage); getrusageError != nil {
		// Invariant: Getrusage fails only for an unknown who or an address it can't write, and this asks
		// `RUSAGE_SELF` into a local.
		panic(getrusageError)
	}
	return float64(usage.Utime.Sec) +
		float64(usage.Utime.Usec)/1e6 +
		float64(usage.Stime.Sec) +
		float64(usage.Stime.Usec)/1e6
}
