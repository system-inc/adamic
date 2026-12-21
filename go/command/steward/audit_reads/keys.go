package audit_reads

// Keys is the tree a trace is audited against, with each unit's key: the seam the command fills from unit_key at the
// commit the fill ran (OpenKeys), and a test fills by hand, so an audit is held without a tree to walk.
type Keys interface {
	// Units are the tree's units, each package with tests, by its directory from the root ("." for the root's own) to
	// its import path.
	Units() map[string]string
	// Tracked says the tree tracks relative, a path from its root, as a file: a submodule's gitlink is none.
	Tracked(relative string) bool
	// Submodule says relative lies inside one of the tree's submodules, whose files its gitlink's commit pins.
	Submodule(relative string) bool
	// Held is what the key of the unit at importPath holds, or why it has none.
	Held(importPath string) (Held, error)
}
