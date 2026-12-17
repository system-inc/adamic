package build_cache

import (
	"fmt"
	"slices"
	"strings"
)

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

// A goModDirective is one directive of a go.mod or go.work: its verb, the arguments after it, and the line it sits on,
// by number and as written, for an error to name.
type goModDirective struct {
	verb      goModToken
	arguments []goModToken
	line      int
	text      string
}

// arrow is where a replace directive's => sits among its arguments, after the old path and its version, if any, and
// before the new path and its version, if any, or why go doesn't read it as a replace.
func (directive goModDirective) arrow() (int, error) {
	arrow := slices.IndexFunc(
		directive.arguments,
		func(token goModToken) bool { return token.text == "=>" && !token.quoted },
	)
	if arrow < 1 || arrow > 2 || len(directive.arguments) < arrow+2 || len(directive.arguments) > arrow+3 {
		return 0, fmt.Errorf("line %d: a replace go doesn't read: %s", directive.line, strings.TrimSpace(directive.text))
	}
	return arrow, nil
}
