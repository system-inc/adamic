package main

// fastCheckArguments are what the fast-check command reads from its arguments: the verdict file's path, and the base
// and candidate revisions, "" for each one not given.
type fastCheckArguments struct {
	verdict   string
	base      string
	candidate string
}
