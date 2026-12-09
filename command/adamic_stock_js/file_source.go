package main

// fileSource is one source the transpiler is handed and answers: its path in the tree, and its text, the TypeScript
// handed it or the JavaScript it emits.
type fileSource struct {
	Path string `json:"path"`
	Text string `json:"text"`
}
