package darwin

// GoList runs go with arguments in the checkout whose darwinPaths are read, with variables laid over the run's own,
// and answers what go wrote on standard output, whole and apart from the rest, how it exited, and what else it said.
// runError is a go that couldn't be run at all. The Darwin step runs it through steward's RunTool (stepGoList), and
// the darwin commands, which run outside a verify, through the machine's go.
type GoList func(arguments []string, variables map[string]string) (
	standardOutput string,
	exitCode int,
	said string,
	runError error,
)
