package audit_reads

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
