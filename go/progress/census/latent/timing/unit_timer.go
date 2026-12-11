package timing

import (
	"encoding/json"
	"time"
)

type UnitTimer struct{ encoder *json.Encoder }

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
