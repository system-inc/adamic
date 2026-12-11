package main

// fileComparison is what the comparer answers of one file: its path, and every place its JavaScript before and after
// the adapter differ in meaning, each with the emitted lines on both sides, none when it means the same.
type fileComparison struct {
	Path        string   `json:"path"`
	Differences []string `json:"differences"`
}
