package ir

// RegExpProgram contains constants compiled and checked before native emission.
type RegExpProgram struct{ Pattern, Flags, Declarations string }

// RegExpReplacement describes the closure `ABI`; Rest is its final array element type.
type RegExpReplacement struct {
	Groups []RegExpReplacementGroup

	Parameters []Type
	Kinds      []int
	RestKind   int
	Rest       Type
	Returns    Type
}

type RegExpReplacementGroup struct {
	Argument int
	Rest     bool
	Name     string
	Optional bool
}

// WildcardRegExpStop is what both backends say for a pattern outside the wildcard grammar.
const WildcardRegExpStop = "a regular expression outside the wildcard grammar isn't compiled yet"
