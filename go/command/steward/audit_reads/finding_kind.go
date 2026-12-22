package audit_reads

// A FindingKind is what a finding is of, for a report that says each kind its own way.
type FindingKind string

const (
	// FindingFile is a tracked file read by content that the unit's declared parts don't hold.
	FindingFile FindingKind = "File"
	// FindingModules is one the key holds all the same, in its modules part alone: a file of the module graph.
	FindingModules FindingKind = "Modules"
	// FindingLookup is a path looked up that no part of the key holds.
	FindingLookup FindingKind = "Lookup"
	// FindingListing is a directory listed that the reads part holds as no set, so an entry added to it moves nothing.
	FindingListing FindingKind = "Listing"
)

// findingKind is the kind of a finding of relative, reached by the way it was. The rest of a key holds files one by one
// in its modules part alone (unit_key.Result's Beyond).
func (held Held) findingKind(relative string, way string) FindingKind {
	switch way {
	case wayLookup:
		return FindingLookup
	case wayListing:
		return FindingListing
	}
	if _, inModules := held.Beyond.Files[relative]; inModules {
		return FindingModules
	}
	return FindingFile
}
