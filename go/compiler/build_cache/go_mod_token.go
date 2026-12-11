package build_cache

// A goModToken is one token of a go.mod line: its text, unquoted when it was a string, and whether it was one, since a
// quoted ( or => is a path, never the punctuation or the arrow.
type goModToken struct {
	text        string
	quoted      bool
	punctuation bool
}

// is says whether the token is the punctuation mark mark.
func (token goModToken) is(mark string) bool {
	return token.punctuation && token.text == mark
}
