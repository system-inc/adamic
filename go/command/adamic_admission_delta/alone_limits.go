package main

import "time"

// aloneLimits are one run alone's limits, each command cut to what is left of the bound when it starts.
type aloneLimits struct {
	// ordinary is the run's limit outside a run alone, which Node's time is read against.
	run, build, ordinary time.Duration
	deadline             time.Time
	// cut names each command of the latest run that started with less than its long limit, so its timeout says
	// nothing about the program.
	cut map[string]bool
}

// bound is command's limit: long, or what is left before the deadline when that is less.
func (limits *aloneLimits) bound(command string, long time.Duration) time.Duration {
	left := within(long, limits.deadline)
	if left < long {
		limits.cut[command] = true
	}
	return left
}

// within is long cut to what is left before deadline, never zero or less, which would read as no limit.
func within(long time.Duration, deadline time.Time) time.Duration {
	return max(min(long, time.Until(deadline)), time.Nanosecond)
}
