package main

// proveArguments are what prove is told: the job it asks, its body but for the command and the commit, which the
// commit decides; the script the command runs, a path tracked at the commit; the revision the job runs at; and whether
// it is a dry run, which pushes nothing and asks Zach to queue nothing.
type proveArguments struct {
	ask      jobAsk
	script   string
	at       string
	isDryRun bool
}
