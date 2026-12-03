// Package timing records sequential latent unit costs separately from findings.
package timing

import (
	"encoding/json"
	"io"
	"syscall"
	"time"
)

type UnitTime struct {
	File        string  `json:"file"`
	Where       string  `json:"where"`
	WallSeconds float64 `json:"wall_seconds"`
	CPUSeconds  float64 `json:"cpu_seconds"`
}

type UnitTimer struct{ encoder *json.Encoder }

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

// Start includes registration, lowering and panic recovery, but excludes writing
// the time record. A nil timer leaves the deterministic census path untimed. The
// returned stop writes the record and returns the write's error to its caller.
func (timer *UnitTimer) Start(file, where string) func() error {
	if timer == nil {
		return func() error {
			// An untimed census has no record to write.
			return nil
		}
	}
	wall, cpu := time.Now(), processCpuSeconds()
	return func() error {
		record := UnitTime{file, where, time.Since(wall).Seconds(), processCpuSeconds() - cpu}
		return timer.encoder.Encode(record)
	}
}
