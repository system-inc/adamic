package child_guard

import (
	"fmt"
	"time"
)

// Error reports a guard termination, separately from a child's nonzero exit.
// Reason is "stalled" or "ceiling". Load is the one-minute load average,
// or "unavailable" on systems without /proc/loadavg.
type Error struct {
	Reason          string
	FirstOutput     bool
	Command         string
	Window, Elapsed time.Duration
	Load            string
}

func (childguardError *Error) Error() string {
	if childguardError.Reason == "stalled" {
		window := "no output"
		if childguardError.FirstOutput {
			window = "no first output"
		}
		return fmt.Sprintf(
			"stalled: %s for %s after %s, load %s (%s)",
			window,
			childguardError.Window,
			childguardError.Elapsed,
			childguardError.Load,
			childguardError.Command,
		)
	}
	return fmt.Sprintf("ceiling: %s", childguardError.Elapsed)
}
