package main

// jobCommit is the commit a job runs at, as an ask names it: the repository, by the name Loom knows it by, and the
// commit's full name.
type jobCommit struct {
	Repository string `json:"repository"`
	Commit     string `json:"sha"`
}
