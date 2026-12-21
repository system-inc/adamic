package audit_reads

// Keys is the tree a trace is audited against, with each unit's key: the seam the command fills from unit_key at the
// commit the fill ran (OpenKeys), and a test fills by hand (GivenKeys), so an audit is held without a tree to walk.
type Keys interface {
	// Units are the tree's units, each package with tests, by its directory from the root ("." for the root's own) to
	// its import path.
	Units() map[string]string
	// Tracked says relative, a path from the tree's root, is a tracked file: the tree's, or one a submodule tracks at
	// the commit its gitlink pins. A gitlink itself is none.
	Tracked(relative string) bool
	// Directory says relative is a directory of the tree, one holding a tracked file beneath it, the tree's or a
	// submodule's ("." for the root).
	Directory(relative string) bool
	// Gitlink is the path of the submodule relative lies in, the gitlink whose commit pins it, and whether it lies in
	// one.
	Gitlink(relative string) (string, bool)
	// Held is what the key of the unit at importPath holds, or why it has none.
	Held(importPath string) (Held, error)
}
