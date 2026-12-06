package ir

// StringCall is one of a string's methods with JavaScript's meaning: slice, codePointAt,
// padStart, padEnd, repeat, indexOf, lastIndexOf, includes, startsWith, endsWith, split,
// trimStart, trimEnd, at (a string, or undefined: a null reference), replace and replaceAll
// with a string pattern, toUpperCase and toLowerCase, and normalize (its form filled in). Arguments are as written;
// lowering filled in any default.
type StringCall struct {
	Method    string
	Value     Expression
	Arguments []Expression
}

func (call StringCall) Type() Type {
	switch call.Method {
	case "codePointAt":
		return MaybeNumber
	case "indexOf", "lastIndexOf":
		return Number
	case "includes", "startsWith", "endsWith":
		return Boolean
	case "split":
		return Array
	}
	return String
}

func (StringCall) node() {}

// MayThrow reports whether a string method can throw a catchable error: each one that can make its
// string longer, past V8's longest. normalize's form that isn't one of the four throws too, but
// normalize is already here for the length, since a decomposition can lengthen any string.
func (call StringCall) MayThrow() bool {
	switch call.Method {
	case "padStart", "padEnd", "repeat", "toUpperCase", "toLowerCase", "normalize", "replace", "replaceAll":
		return true
	}
	return false
}
