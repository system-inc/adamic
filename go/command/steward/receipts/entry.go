package receipts

// An EntryKind is what a tree holds at a path.
type EntryKind string

const (
	EntryFile   EntryKind = "File"
	EntryLink   EntryKind = "Link"
	EntryFolder EntryKind = "Folder"
	// EntryNothing is a path the tree holds nothing at.
	EntryNothing EntryKind = "Nothing"
)

const (
	linkMode      = "120000"
	submoduleMode = "160000"
	folderMode    = "040000"
)

// An entry is what git's listing says of one path: its mode and git's id of what it holds, a folder's own among them. A
// submodule is the folder its files are in, by its commit.
type entry struct {
	mode string
	id   string
}

func (held entry) kind() EntryKind {
	switch held.mode {
	case "":
		return EntryNothing
	case linkMode:
		return EntryLink
	case folderMode, submoduleMode:
		return EntryFolder
	}
	return EntryFile
}
