package fuzz

// uniformLength is count copies of a group, and how many bytes and units that is. align is the
// group's units, so a cut on a multiple of it never splits a code point: a slice that did would be
// built, not shared.
type uniformLength struct {
	units, bytes, align int
}

func (length uniformLength) sliceBytes(start, end int) int {
	return (end - start) * length.bytes / length.units
}
