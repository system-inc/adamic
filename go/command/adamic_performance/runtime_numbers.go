package main

// runtimeNumbers are one runtime's numbers for a program over the rounds: its wall time and its user time, the CPU
// time it spent in user mode across every thread, in milliseconds, and the median of its peak resident sets in KiB.
type runtimeNumbers struct {
	Wall    spread `json:"wall"`
	User    spread `json:"user"`
	PeakKiB int64  `json:"peakKiB"`
}

// judged is the spread a program with judge is judged on: its wall time when judge is wall, and its user time
// otherwise, since a parallel program spends more user time with more threads by design.
func (numbers runtimeNumbers) judged(judge string) spread {
	if judge == "wall" {
		return numbers.Wall
	}
	return numbers.User
}
