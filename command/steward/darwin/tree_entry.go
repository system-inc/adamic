package darwin

// treeEntry is one entry of a commit's whole tree, as git ls-tree -r prints it: its mode, its kind (blob, or commit for
// a gitlink), its object and its path.
type treeEntry struct {
	mode   string
	kind   string
	object string
	path   string
}
