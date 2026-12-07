package build_cache

import "slices"

// A readsFile is one product's read sets as its <name key>.reads file holds them (readsPath), in the format
// readsVersion names.
type readsFile struct {
	Version string    `json:"version"`
	Name    string    `json:"name"`
	Sets    []readSet `json:"sets"`
	// Retired names the older sets this file's product gave up because they read a product that read this one back, a
	// ring no lookup uses and recordUnion would refuse the next set for (retireRing, #7hmjmvm): each is a setId, the
	// file sorted by it and holding each once. A union (unionReads) leaves out of an older file's sets any a newer file
	// retires, so a set a build copied in from the build cache's seed, which still holds it, never comes back; Loom's
	// copy-in does the same when it merges this file into the cache (builder/copyin.go), and a binary from before the
	// field reads it as an unknown one, the ring check then refusing as it did. An entry stays only while it did
	// something: it dropped a set in the union this write read, it was made by this write, or it names no set in the
	// file (withReads), so a seed that no longer holds the set lets it go, and a set recorded again under the same
	// identity (recordUnion) takes it out at once.
	Retired []string `json:"retired,omitempty"`
	// applied is the entries of Retired that dropped a set while the file's places were read together (unionReads), and
	// the ones this write made (retire): what withReads holds the file's Retired to. Never written.
	applied map[string]bool
}

// retire drops from file every set whose identity is in ids, and records each id as retired by this write. With traces
// named it drops only those sets of the traces: an identity hashes a set's key and entries and never its trace, so a
// set of another trace with the same key and entries stays, and the id is then not recorded as retired (settleRetired
// leaves out an identity a set in the file holds).
func (file *readsFile) retire(ids map[string]bool, traces []string) {
	file.Sets = slices.DeleteFunc(file.Sets, func(set readSet) bool {
		return ids[setId(set)] && (traces == nil || slices.Contains(traces, set.Trace))
	})
	if file.applied == nil {
		file.applied = map[string]bool{}
	}
	for id := range ids {
		file.Retired = append(file.Retired, id)
		file.applied[id] = true
	}
}

// settleRetired puts file's Retired in its written form: each identity once and in order, and only the ones that did
// something (readsFile.Retired): one this write or the union it read applied, and none a set in the file holds, so a
// set recorded again under an identity that was retired takes it out.
func (file *readsFile) settleRetired() {
	held := map[string]bool{}
	for _, set := range file.Sets {
		held[setId(set)] = true
	}
	file.Retired = slices.DeleteFunc(
		sortedRetired(file.Retired),
		func(id string) bool { return held[id] || !file.applied[id] },
	)
}
