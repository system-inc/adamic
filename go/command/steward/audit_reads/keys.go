package audit_reads

// Keys is the tree a trace is audited against, with each unit's key: the seam the command fills from unit_key at the
// commit the fill ran (Keyed), and a test fills by hand, so an audit is held without a tree to walk.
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

// Held is what a unit's key holds of the tree: every tracked path when Whole, the key being the tree's, and otherwise
// the paths it holds by their content and those it holds by name alone, each from the tree's root.
type Held struct {
	Whole   bool
	Content map[string]bool
	Names   map[string]bool
}

// holds says the key holds relative, a tracked path: by its content or by its name.
func (held Held) holds(relative string) bool {
	return held.Whole || held.Content[relative] || held.Names[relative]
}
