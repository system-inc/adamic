package audit_reads

import (
	"github.com/system-inc/adamic/go/command/steward/unit_key"
)

// Held is what a unit's key holds of the tree, as unit_key's Result says it (Declared, Beyond, ReadNames): what its
// declared parts hold by content, what the rest of it holds, and the paths it holds by name alone.
type Held struct {
	Declared unit_key.PathMatcher
	Beyond   unit_key.PathMatcher
	Names    map[string]bool
}

// heldContent is why a content read of relative is no finding, "" when it is one: a declared part holds it, or, for a
// path inside a submodule, the submodule's gitlink, which a reads line can name. A read the key holds only beyond its
// declared parts, or by name alone, is a finding (Adamic Loom's ruling 1 on #v5qe2nm: the check fails closed).
func (held Held) heldContent(relative, gitlink string) string {
	if reads, rule := held.Declared.Reads(relative); reads {
		return rule
	}
	if gitlink != "" {
		if reads, rule := held.Declared.Reads(gitlink); reads {
			return rule
		}
	}
	return ""
}

// heldLookup says the key holds relative for a lookup, which asks only whether and as what it is there: any part holds
// it by content, the whole tree among them, or by the gitlink of the submodule it lies in, or the key holds it by name.
func (held Held) heldLookup(relative, gitlink string) bool {
	for _, path := range []string{relative, gitlink} {
		if path == "" {
			continue
		}
		declared, _ := held.Declared.Reads(path)
		beyond, _ := held.Beyond.Reads(path)
		if declared || beyond || held.Names[path] {
			return true
		}
	}
	return false
}

// whyFinding is what a finding says of how the key holds relative, a content read it doesn't declare: beyond its
// declared parts, by name alone, or not at all.
func (held Held) whyFinding(relative string) string {
	if reads, rule := held.Beyond.Reads(relative); reads {
		return "held only beyond the unit's declared parts: " + rule
	}
	if held.Names[relative] {
		return "held by name alone, so an edit to it moves nothing"
	}
	return "no part of the key holds it"
}
