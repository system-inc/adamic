package main

// jobAsk is the body of a mind's `POST /jobs` as prove sends it, each key one Zach's Jobs takes (ahra's
// modules/loom/LoomJobsApi.ts LoomJobAskKeys, loomJobAskBody), and none it doesn't: the kind, always proof; the
// command, steward's fixed opening and the commit's script; the task it is for and what it proves; the commit it runs
// at, on GitHub, which the node road fetches it from; and the least size of its machine, its ceiling and the one file
// it keeps when the mind names them. It names no owner, no machine and no priority: the owner is the mind
// `X-Loom-Mind` names for the token, Zach places it, and Zach takes no priority as null.
type jobAsk struct {
	Kind           string    `json:"kind"`
	Command        string    `json:"command"`
	Task           string    `json:"task"`
	Title          string    `json:"title"`
	At             jobCommit `json:"at"`
	AtOnGitHub     bool      `json:"atOnGitHub"`
	Size           string    `json:"size,omitempty"`
	CeilingSeconds int64     `json:"ceilingSeconds,omitempty"`
	Keep           string    `json:"keep,omitempty"`
}
