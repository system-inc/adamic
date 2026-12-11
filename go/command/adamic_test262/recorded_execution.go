package main

type recordedExecution struct {
	Stdout, Stderr []byte
	Exit           int
	Signal         string
	TimedOut       bool
}

// execution leaves CpuLimited unset: the cache never records a run that timed out, and CpuLimited comes only with
// TimedOut.
func (value recordedExecution) execution() execution {
	return execution{
		Stdout:   string(value.Stdout),
		Stderr:   string(value.Stderr),
		Exit:     value.Exit,
		Signal:   value.Signal,
		TimedOut: value.TimedOut,
	}
}
