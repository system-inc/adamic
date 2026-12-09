package executors

// Rule is one executor rule of executors.txt: the executor that runs for the paths its glob matches.
type Rule struct {
	Executor string
	Glob     string
}
