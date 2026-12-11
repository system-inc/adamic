package tracked

// An Entry is one tracked path: its git mode (100644, 100755, 120000, or 160000 for a submodule's gitlink), its object
// (the blob it holds, or the commit a gitlink names), and its path in the repository, slash-separated.
type Entry struct {
	Mode   string
	Object string
	Path   string
}

// Submodule reports whether the entry is a gitlink: a submodule's commit, not a file.
func (entry Entry) Submodule() bool {
	return entry.Mode == "160000"
}
