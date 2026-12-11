package main

type recordedExecution struct {
	Stdout, Stderr []byte
	Exit           int
	Signal         string
	TimedOut       bool
}

func (value recordedExecution) execution() execution {
	return execution{string(value.Stdout), string(value.Stderr), value.Exit, value.Signal, value.TimedOut}
}
