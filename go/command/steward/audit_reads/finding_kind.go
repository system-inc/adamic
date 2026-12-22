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
	// FindingListing is a directory listed that the reads part holds as no set, so an entry added to it may not move
	// the key.
	FindingListing FindingKind = "Listing"
)
