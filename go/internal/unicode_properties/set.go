package unicode_properties

// Set is a set of code points, including surrogates. Nil is empty.
type Set struct {
	Ranges []Range
}

// Contains reports whether codePoint is in the set. Values outside 0..U+10FFFF
// are not, and a negative rune is not a code point.
func (set *Set) Contains(codePoint rune) bool {
	if set == nil || codePoint < 0 || codePoint > 0x10FFFF {
		return false
	}
	cp := uint32(codePoint)
	ranges := set.Ranges
	lo, hi := 0, len(ranges)
	for lo < hi {
		mid := (lo + hi) / 2
		if ranges[mid].End < cp {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo < len(ranges) && ranges[lo].Start <= cp
}

// Complement is the set of code points from 0 to U+10FFFF that are not in `set`.
// That is what \P matches when \p matches `set`.
func (set *Set) Complement() *Set {
	ranges := []Range(nil)
	if set != nil {
		ranges = set.Ranges
	}
	var out []Range
	next := uint32(0)
	for _, span := range ranges {
		if span.Start > next {
			out = append(out, Range{Start: next, End: span.Start - 1})
		}
		if span.End == 0x10FFFF {
			return &Set{Ranges: out}
		}
		next = span.End + 1
	}
	if next <= 0x10FFFF {
		out = append(out, Range{Start: next, End: 0x10FFFF})
	}
	return &Set{Ranges: out}
}
