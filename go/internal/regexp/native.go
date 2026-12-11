package regexp

func nativeFlags(flags Flags) int {
	result := 0
	for bit, on := range []bool{
		flags.IgnoreCase,
		flags.Multiline,
		unicodeMode(flags),
		flags.Global,
		flags.Sticky,
		flags.HasIndices,
		flags.UnicodeSets,
		flags.DotAll,
	} {
		if on {
			result |= 1 << bit
		}
	}
	return result
}
