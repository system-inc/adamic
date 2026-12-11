package unicode_properties

import "sort"

// Property is one resolved \p{...} escape. Every spelling of one property
// resolves to the same Set, or for a property of strings the same Sequences,
// so that identity is the property's: "gc=Ll" and "Lowercase_Letter" share a
// Set, and "sc=Latin" and "scx=Latin" do not.
type Property struct {
	Kind Kind
	// Set is non-nil for KindCodePoints. Callers must not modify it.
	Set *Set
	// Sequences is non-nil for KindStrings: each string is one sequence the
	// property matches, sorted in code-point order. Callers must not modify it.
	Sequences []string
}

// Contains reports whether a code point is in a code-point property.
func (property Property) Contains(codePoint rune) bool {
	if property.Kind != KindCodePoints {
		return false
	}
	return property.Set.Contains(codePoint)
}

// ContainsSequence reports whether text is one of a string property's sequences.
func (property Property) ContainsSequence(text string) bool {
	if property.Kind != KindStrings {
		return false
	}
	index := sort.Search(len(property.Sequences), func(index int) bool {
		return property.Sequences[index] >= text
	})
	return index < len(property.Sequences) && property.Sequences[index] == text
}
