package main

// changedFile is one file an adapter changes: its path in the tree, and its object before and after the adapter,
// absentObject for a side where it isn't.
type changedFile struct {
	path   string
	before string
	after  string
}
