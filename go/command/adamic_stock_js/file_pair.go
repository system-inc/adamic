package main

// filePair is one file's JavaScript as emitted before an adapter and after it, as the comparer is handed it.
type filePair struct {
	Path   string `json:"path"`
	Before string `json:"before"`
	After  string `json:"after"`
}
