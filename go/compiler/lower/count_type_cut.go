package lower

// countTypeCut is what the walk of lowering_count_types_reach.go found, by key: the functions the bounded calls keyed
// by it reach, a set present for every key a call is keyed by, and whether a call keyed by it isn't bounded.
type countTypeCut struct {
	reached map[int]map[int]bool
	unknown map[int]bool
}

// rule is the rule key's row follows. A nil cut gives every target its whole row.
func (cut *countTypeCut) rule(key int) countTypeRule {
	if cut == nil || cut.unknown[key] {
		return countTypeWhole
	}
	if _, called := cut.reached[key]; called {
		return countTypeReached
	}
	return countTypeUncalled
}
