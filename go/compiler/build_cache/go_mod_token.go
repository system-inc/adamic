package build_cache

import "strconv"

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

// spelled is the token as a directive's line spells it: quoted when it was a string.
func (token goModToken) spelled() string {
	if token.quoted {
		return strconv.Quote(token.text)
	}
	return token.text
}
